//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const fixtureNginx = "nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652"

func serviceFixture(t *testing.T, name string, port int64, image string) (*kubernetes.Clientset, dynamic.Interface, *unstructured.Unstructured) {
	t.Helper()
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	managers, err := admin.CoreV1().Pods(systemNS).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
	if err != nil || len(managers.Items) != 1 || len(managers.Items[0].Spec.Containers) != 1 || managers.Items[0].Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") {
		t.Fatal("installed operator image does not match fixture")
	}
	app := createApplication(t, provision, name)
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("TEST_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	writer, err := dynamic.NewForConfig(actorConfig(t, cfg, "configuration-writers"))
	if err != nil {
		t.Fatal(err)
	}
	patch := fmt.Sprintf(`{"spec":{"port":%d,"image":%q}}`, port, image)
	app, err = writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	control := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": api.ControlName(app.GetUID()), "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": app.GetName(), "namespace": app.GetNamespace(), "uid": string(app.GetUID())}, "intent": "running"}}}
	control, err = provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("application=%s generation=%d control=%s generation=%d", app.GetUID(), app.GetGeneration(), control.GetUID(), control.GetGeneration())
	return admin, writer, app
}

func waitService(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured, port int32) *corev1.Service {
	t.Helper()
	name, err := operator.ResourceName(app.GetName(), "service")
	if err != nil {
		t.Fatal(err)
	}
	var svc *corev1.Service
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		s, err := admin.CoreV1().Services(app.GetNamespace()).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		svc = s
		return len(s.Spec.Ports) == 1 && s.Spec.Ports[0].Port == port && s.Spec.Ports[0].TargetPort.StrVal == "app", nil
	})
	if err != nil {
		t.Fatalf("Service unavailable: %v", err)
	}
	return svc
}

func newClientPod(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) string {
	t.Helper()
	name := app.GetName() + "-client"
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.GetNamespace()}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "client", Image: fixtureNginx, Command: []string{"sleep", "3600"}}}}}
	if _, err := admin.CoreV1().Pods(app.GetNamespace()).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = admin.CoreV1().Pods(app.GetNamespace()).Delete(context.Background(), name, metav1.DeleteOptions{})
	})
	err := wait.PollUntilContextTimeout(t.Context(), time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		p, err := admin.CoreV1().Pods(app.GetNamespace()).Get(ctx, name, metav1.GetOptions{})
		return err == nil && p.Status.Phase == corev1.PodRunning, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func probe(t *testing.T, app *unstructured.Unstructured, name string, svc *corev1.Service, expected ...string) {
	t.Helper()
	seen := map[string]bool{}
	err := wait.PollUntilContextTimeout(t.Context(), time.Second, 3*time.Minute, true, func(ctx context.Context) (bool, error) {
		args := []string{"--kubeconfig", os.Getenv("KUBECONFIG"), "--context", os.Getenv("TEST_CONTEXT"), "-n", app.GetNamespace(), "exec", name, "--"}
		url := fmt.Sprintf("http://%s:%d/", svc.Spec.ClusterIP, svc.Spec.Ports[0].Port)
		if len(expected) > 1 {
			// A rolling update has a limited overlap window. Open separate
			// connections from the same client without repeated exec latency.
			args = append(args, "sh", "-c", "for i in $(seq 1 32); do curl -fsS --max-time 2 \"$1\"; done", "probe", url)
		} else {
			args = append(args, "curl", "-fsS", "--max-time", "3", url)
		}
		out, err := exec.CommandContext(ctx, "kubectl", args...).Output()
		if err != nil {
			return false, nil
		}
		for _, want := range expected {
			if strings.Contains(string(out), want) {
				seen[want] = true
			}
		}
		return len(seen) == len(expected), nil
	})
	if err != nil {
		t.Fatalf("missing Service responses %v: %v", expected, err)
	}
}

func TestInternalService(t *testing.T) {
	admin, writer, app := serviceFixture(t, "internal-service", 80, "nginx:latest")
	svc := waitService(t, admin, app, 80)
	probe(t, app, newClientPod(t, admin, app), svc, "Welcome to nginx")
	ctx := t.Context()
	// Give a second project the same Application name and independent control.
	const otherNS = "service-isolation"
	if _, err := admin.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: otherNS}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, grant := range []struct {
		name, group string
		verbs       []string
	}{{"service-provisioner", "paas-engine:provisioners", []string{"create", "get"}}, {"service-writer", "paas-engine:configuration-writers", []string{"get", "patch"}}} {
		role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: grant.name}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{apps.Resource}, Verbs: grant.verbs}}}
		if _, err := admin.RbacV1().Roles(otherNS).Create(ctx, role, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: grant.name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: grant.name}, Subjects: []rbacv1.Subject{{Kind: "Group", APIGroup: rbacv1.GroupName, Name: grant.group}}}
		if _, err := admin.RbacV1().RoleBindings(otherNS).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, _, provision := clients(t)
	if err := wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 15*time.Second, true, func(ctx context.Context) (bool, error) {
		_, e := provision.Resource(apps).Namespace(otherNS).Get(ctx, app.GetName(), metav1.GetOptions{})
		return apierrors.IsNotFound(e), nil
	}); err != nil {
		t.Fatal("second project grant unavailable")
	}
	other := createApplicationIn(t, provision, app.GetName(), otherNS)
	if err := wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 15*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := writer.Resource(apps).Namespace(otherNS).Patch(ctx, other.GetName(), types.MergePatchType, []byte(`{"spec":{"port":80,"image":"nginx:latest"}}`), metav1.PatchOptions{})
		if apierrors.IsForbidden(err) {
			return false, nil
		}
		return err == nil, err
	}); err != nil {
		t.Fatal(err)
	}
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	otherControl := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": api.ControlName(other.GetUID()), "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": other.GetName(), "namespace": other.GetNamespace(), "uid": string(other.GetUID())}, "intent": "running"}}}
	if _, err := provision.Resource(controls).Namespace(systemNS).Create(ctx, otherControl, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	otherService := waitService(t, admin, other, 80)
	if other.GetUID() == app.GetUID() || otherService.Spec.ClusterIP == svc.Spec.ClusterIP || otherService.Spec.Selector["paas.mhmirzaei.ir/application-uid"] != string(other.GetUID()) {
		t.Fatal("project Service identities overlap")
	}
	probe(t, other, newClientPod(t, admin, other), otherService, "Welcome to nginx")
	controlName := api.ControlName(app.GetUID())
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "fixture-service-manager"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, ResourceNames: []string{controlName}, Verbs: []string{"get", "patch"}}}}
	if _, err := admin.RbacV1().Roles(systemNS).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: role.Name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "Group", APIGroup: rbacv1.GroupName, Name: "paas-engine:management"}}}
	if _, err := admin.RbacV1().RoleBindings(systemNS).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("TEST_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	manager, err := dynamic.NewForConfig(actorConfig(t, cfg, "management"))
	if err != nil {
		t.Fatal(err)
	}
	resource := manager.Resource(controls).Namespace(systemNS)
	err = wait.PollUntilContextTimeout(ctx, time.Second, 30*time.Second, true, func(ctx context.Context) (bool, error) {
		_, e := resource.Get(ctx, controlName, metav1.GetOptions{})
		return e == nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	patchIntent := func(current *unstructured.Unstructured, intent string) (*unstructured.Unstructured, error) {
		if current.GetName() != controlName || current.GetUID() == "" || current.GetResourceVersion() == "" {
			t.Fatal("invalid control identity")
		}
		ref, found, err := unstructured.NestedMap(current.Object, "spec", "applicationRef")
		if err != nil || !found || ref["uid"] != string(app.GetUID()) || ref["name"] != app.GetName() || ref["namespace"] != app.GetNamespace() {
			t.Fatal("unexpected binding")
		}
		patch, err := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": current.GetUID()},
			{"op": "test", "path": "/metadata/resourceVersion", "value": current.GetResourceVersion()},
			{"op": "test", "path": "/spec/applicationRef", "value": ref},
			{"op": "replace", "path": "/spec/intent", "value": intent},
		})
		if err != nil {
			t.Fatal(err)
		}
		return resource.Patch(ctx, controlName, types.JSONPatchType, patch, metav1.PatchOptions{})
	}
	initial, err := resource.Get(ctx, controlName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	control, err := patchIntent(initial, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	depName, _ := operator.ResourceName(app.GetName(), "deployment")
	err = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, depName, metav1.GetOptions{})
		if e != nil || d.Spec.Replicas == nil || *d.Spec.Replicas != 0 || d.Status.Replicas != 0 {
			return false, nil
		}
		slices, e := admin.DiscoveryV1().EndpointSlices(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: discoveryv1.LabelServiceName + "=" + svc.Name})
		if e != nil {
			return false, e
		}
		for _, slice := range slices.Items {
			for _, ep := range slice.Endpoints {
				if ep.Conditions.Ready == nil || *ep.Conditions.Ready {
					return false, nil
				}
			}
		}
		return true, nil
	})
	if err != nil {
		t.Fatalf("stop did not drain endpoints: %v", err)
	}
	changed, err := writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"nginx:stable"}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Check the exact input pair after both the stopped edit and the start.
	waitServiceObservation := func(target *unstructured.Unstructured) {
		t.Helper()
		managers, err := admin.CoreV1().Pods(systemNS).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
		if err != nil || len(managers.Items) != 1 {
			t.Fatal("expected one manager")
		}
		err = wait.PollUntilContextTimeout(ctx, time.Second, 45*time.Second, true, func(ctx context.Context) (bool, error) {
			data, err := admin.CoreV1().Pods(systemNS).GetLogs(managers.Items[0].Name, &corev1.PodLogOptions{TailLines: ptr(int64(300))}).DoRaw(ctx)
			if err != nil {
				return false, err
			}
			for _, line := range strings.Split(string(data), "\n") {
				if !matchesReconciliation(line, changed, "service reconciled") {
					continue
				}
				var record struct {
					ApplicationUID    types.UID
					ControlUID        types.UID
					ControlGeneration int64
				}
				if json.Unmarshal([]byte(line), &record) == nil && record.ApplicationUID == changed.GetUID() && record.ControlUID == target.GetUID() && record.ControlGeneration == target.GetGeneration() {
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			t.Fatal("no current Service observation", err)
		}
	}
	waitServiceObservation(control)
	held, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, depName, metav1.GetOptions{})
	if err != nil || held.Spec.Replicas == nil || *held.Spec.Replicas != 0 || held.Status.Replicas != 0 {
		t.Fatal("stopped edit activated the workload")
	}
	runningControl, err := patchIntent(control, "running")
	if err != nil {
		t.Fatal(err)
	}
	waitServiceObservation(runningControl)
	current, err := admin.CoreV1().Services(app.GetNamespace()).Get(ctx, svc.Name, metav1.GetOptions{})
	if err != nil || current.UID != svc.UID || current.Spec.ClusterIP != svc.Spec.ClusterIP {
		t.Fatal("stop/start changed Service identity")
	}
	d, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, depName, metav1.GetOptions{})
	if err != nil || d.Spec.Replicas == nil || *d.Spec.Replicas != 0 {
		t.Fatal("stopped workload reactivated")
	}
	t.Logf("stop control=%s generation=%d start generation=%d edited application=%s generation=%d", control.GetUID(), control.GetGeneration(), runningControl.GetGeneration(), changed.GetUID(), changed.GetGeneration())
	t.Log("selected=1 executed=1 nginx:latest internal response verified")
}

func TestNamedTargetPortRollout(t *testing.T) {
	admin, writer, app := serviceFixture(t, "named-service", 8080, "paas-engine/nginx-fixture:ports")
	svc := waitService(t, admin, app, 8080)
	clientPod := newClientPod(t, admin, app)
	probe(t, app, clientPod, svc, "old-port")
	depName, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	deployments := admin.AppsV1().Deployments(app.GetNamespace())
	var before *appsv1.Deployment
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := deployments.Get(ctx, depName, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		before = d
		return d.Status.AvailableReplicas == 1 && d.Status.ObservedGeneration == d.Generation, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Resource(apps).Namespace(app.GetNamespace()).Patch(t.Context(), app.GetName(), types.MergePatchType, []byte(`{"spec":{"port":9090}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	next := waitService(t, admin, app, 9090)
	if next.UID != svc.UID || next.Spec.ClusterIP != svc.Spec.ClusterIP {
		t.Fatal("Service allocation changed")
	}
	err = wait.PollUntilContextTimeout(t.Context(), 200*time.Millisecond, time.Minute, true, func(ctx context.Context) (bool, error) {
		slices, err := admin.DiscoveryV1().EndpointSlices(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: discoveryv1.LabelServiceName + "=" + next.Name})
		if err != nil {
			return false, err
		}
		ports := map[int32]bool{}
		for _, s := range slices.Items {
			for _, p := range s.Ports {
				for _, endpoint := range s.Endpoints {
					if p.Name != nil && *p.Name == "app" && p.Port != nil && endpoint.Conditions.Ready != nil && *endpoint.Conditions.Ready && endpoint.TargetRef != nil {
						ports[*p.Port] = true
					}
				}
			}
		}
		return ports[8080] && ports[9090], nil
	})
	if err != nil {
		t.Fatalf("mixed EndpointSlices missing: %v", err)
	}
	probe(t, app, clientPod, next, "old-port", "new-port")
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := deployments.Get(ctx, depName, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		return d.UID == before.UID && d.Generation > before.Generation && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1 && d.Spec.Template.Spec.Containers[0].Ports[0].ContainerPort == 9090, nil
	})
	if err != nil {
		t.Fatal("managed port rollout did not settle", err)
	}
	t.Log("selected=1 executed=1 both named-port endpoints returned responses")
}
