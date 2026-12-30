//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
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
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const fixtureNginx = "nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652"

func serviceFixture(t *testing.T, name string, port int64, image string) (*kubernetes.Clientset, dynamic.Interface, *unstructured.Unstructured, *unstructured.Unstructured) {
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
	control := provisionControl(t, provision, app, "running")
	t.Logf("application=%s generation=%d control=%s generation=%d", app.GetUID(), app.GetGeneration(), control.GetUID(), control.GetGeneration())
	return admin, writer, app, control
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
		return len(s.Spec.Ports) == 1 && s.Spec.Ports[0].Port == port, nil
	})
	if err != nil {
		t.Fatalf("Service unavailable: %v", err)
	}
	owner := metav1.GetControllerOf(svc)
	p := svc.Spec.Ports[0]
	selector := map[string]string{"paas.mhmirzaei.ir/application-uid": string(app.GetUID()), "app.kubernetes.io/managed-by": "paas-engine-operator"}
	if owner == nil || owner.APIVersion != api.GroupVersion.String() || owner.Kind != "Application" || owner.Name != app.GetName() || owner.UID != app.GetUID() ||
		svc.Spec.Type != corev1.ServiceTypeClusterIP || svc.Spec.ClusterIP == "" || svc.Spec.ClusterIP == corev1.ClusterIPNone ||
		!reflect.DeepEqual(svc.Spec.Selector, selector) || p.Name != "app" || p.Protocol != corev1.ProtocolTCP || p.TargetPort != intstr.FromString("app") {
		t.Fatal("unexpected Service ownership, selector, allocation or port")
	}
	return svc
}

func sameAllocation(t *testing.T, before, after *corev1.Service) {
	t.Helper()
	if before.UID != after.UID || before.Spec.ClusterIP != after.Spec.ClusterIP ||
		!reflect.DeepEqual(before.Spec.ClusterIPs, after.Spec.ClusterIPs) ||
		!reflect.DeepEqual(before.Spec.IPFamilies, after.Spec.IPFamilies) ||
		!reflect.DeepEqual(before.Spec.IPFamilyPolicy, after.Spec.IPFamilyPolicy) {
		t.Fatal("Service identity or allocation changed")
	}
}

// Verify the endpoint numbers against the actual ready Pods of this Deployment.
// The Service's frontend port alone cannot distinguish the two revisions.
func waitEndpoints(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured, svc *corev1.Service, ports ...int32) {
	t.Helper()
	ns := app.GetNamespace()
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	dep, err := admin.AppsV1().Deployments(ns).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil || !metav1.IsControlledBy(dep, app) {
		t.Fatal("expected the Application's Deployment", err)
	}
	err = wait.PollUntilContextTimeout(t.Context(), 200*time.Millisecond, time.Minute, true, func(ctx context.Context) (bool, error) {
		slices, err := admin.DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{LabelSelector: discoveryv1.LabelServiceName + "=" + svc.Name})
		if err != nil {
			return false, err
		}
		seen := map[int32]types.UID{}
		for _, slice := range slices.Items {
			if !metav1.IsControlledBy(&slice, svc) {
				return false, fmt.Errorf("foreign EndpointSlice")
			}
			for _, ep := range slice.Endpoints {
				if ep.Conditions.Ready == nil || !*ep.Conditions.Ready {
					continue
				}
				ref := ep.TargetRef
				if ref == nil || ref.Kind != "Pod" || ref.Namespace != ns || len(slice.Ports) != 1 {
					return false, fmt.Errorf("invalid endpoint identity or port count")
				}
				p := slice.Ports[0]
				if p.Name == nil || *p.Name != "app" || p.Protocol == nil || *p.Protocol != corev1.ProtocolTCP || p.Port == nil {
					return false, fmt.Errorf("invalid named endpoint port")
				}
				pod, err := admin.CoreV1().Pods(ns).Get(ctx, ref.Name, metav1.GetOptions{})
				if apierrors.IsNotFound(err) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				if pod.DeletionTimestamp != nil || len(pod.Status.ContainerStatuses) != 1 || !pod.Status.ContainerStatuses[0].Ready {
					return false, nil
				}
				if pod.UID != ref.UID || len(ep.Addresses) != 1 || ep.Addresses[0] != pod.Status.PodIP ||
					!labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(pod.Labels)) ||
					len(pod.Spec.Containers) != 1 || len(pod.Spec.Containers[0].Ports) != 1 {
					return false, fmt.Errorf("endpoint did not identify a selected Pod")
				}
				port := pod.Spec.Containers[0].Ports[0]
				rsRef := metav1.GetControllerOf(pod)
				if port.Name != "app" || port.Protocol != corev1.ProtocolTCP || port.ContainerPort != *p.Port || rsRef == nil || rsRef.Kind != "ReplicaSet" {
					return false, fmt.Errorf("endpoint did not match Pod port or owner")
				}
				rs, err := admin.AppsV1().ReplicaSets(ns).Get(ctx, rsRef.Name, metav1.GetOptions{})
				if err != nil {
					return false, err
				}
				if rs.UID != rsRef.UID || !metav1.IsControlledBy(rs, dep) {
					return false, fmt.Errorf("endpoint outside the Deployment")
				}
				seen[*p.Port] = pod.UID
			}
		}
		if len(seen) != len(ports) {
			return false, nil
		}
		for _, port := range ports {
			if seen[port] == "" {
				return false, nil
			}
		}
		t.Logf("namespace=%s application=%s service=%s ready endpoints (port to Pod UID)=%v", ns, app.GetUID(), svc.UID, seen)
		return true, nil
	})
	if err != nil {
		t.Fatal("missing ready owned endpoints", err)
	}
}

func newClientPod(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) string {
	t.Helper()
	name := app.GetName() + "-client"
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.GetNamespace()}, Spec: corev1.PodSpec{
		AutomountServiceAccountToken: ptr(false),
		Containers:                   []corev1.Container{{Name: "client", Image: fixtureNginx, Command: []string{"sleep", "3600"}}},
	}}
	created, err := admin.CoreV1().Pods(app.GetNamespace()).Create(t.Context(), pod, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := admin.CoreV1().Pods(app.GetNamespace()).Delete(ctx, name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &created.UID}}); err != nil && !apierrors.IsNotFound(err) {
			t.Error("client cleanup failed", err)
		}
	})
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		p, err := admin.CoreV1().Pods(app.GetNamespace()).Get(ctx, name, metav1.GetOptions{})
		return err == nil && p.UID == created.UID && len(p.Status.ContainerStatuses) == 1 && p.Status.ContainerStatuses[0].Ready, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func probe(t *testing.T, app *unstructured.Unstructured, name string, svc *corev1.Service, expected ...string) {
	t.Helper()
	err := wait.PollUntilContextTimeout(t.Context(), time.Second, 3*time.Minute, true, func(ctx context.Context) (bool, error) {
		args := []string{"--kubeconfig", os.Getenv("KUBECONFIG"), "--context", os.Getenv("TEST_CONTEXT"), "-n", app.GetNamespace(), "exec", name, "--"}
		url := fmt.Sprintf("http://%s:%d/", svc.Spec.ClusterIP, svc.Spec.Ports[0].Port)
		if len(expected) > 1 {
			// A rolling update has a limited overlap window. Open separate
			// connections from the same client without repeated exec latency.
			args = append(args, "sh", "-ec", "for i in $(seq 1 32); do curl -fsS --max-time 2 \"$1\"; done", "probe", url)
		} else {
			args = append(args, "curl", "-fsS", "--max-time", "3", url)
		}
		out, err := exec.CommandContext(ctx, "kubectl", args...).Output()
		if err != nil {
			return false, nil
		}
		for _, want := range expected {
			if !strings.Contains(string(out), want) {
				return false, nil
			}
		}
		return true, nil
	})
	if err != nil {
		t.Fatalf("missing Service responses %v: %v", expected, err)
	}
}

var lifecycleControls = schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}

func provisionControl(t *testing.T, provision dynamic.Interface, app *unstructured.Unstructured, intent string) *unstructured.Unstructured {
	t.Helper()
	ctx := t.Context()
	live, err := provision.Resource(apps).Namespace(app.GetNamespace()).Get(ctx, app.GetName(), metav1.GetOptions{})
	if err != nil || live.GetUID() != app.GetUID() || live.GetGeneration() != app.GetGeneration() || live.GetDeletionTimestamp() != nil {
		t.Fatal("Application identity changed before provisioning", err)
	}
	control := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl",
		"metadata": map[string]any{"name": api.ControlName(live.GetUID()), "namespace": systemNS},
		"spec": map[string]any{
			"applicationRef": map[string]any{"name": live.GetName(), "namespace": live.GetNamespace(), "uid": string(live.GetUID())},
			"intent":         intent,
		},
	}}
	created, err := provision.Resource(lifecycleControls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{})
	if err != nil || created.GetUID() == "" || created.GetName() != control.GetName() || !reflect.DeepEqual(created.Object["spec"], control.Object["spec"]) {
		t.Fatal("protected control was not bound to the provisioned Application", err)
	}
	return created
}

func managementResource(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured, roleName string) dynamic.ResourceInterface {
	t.Helper()
	ctx := t.Context()
	controlName := api.ControlName(app.GetUID())
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: roleName}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, ResourceNames: []string{controlName}, Verbs: []string{"get", "patch"}}}}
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
	resource := manager.Resource(lifecycleControls).Namespace(systemNS)
	err = wait.PollUntilContextTimeout(ctx, time.Second, 30*time.Second, true, func(ctx context.Context) (bool, error) {
		_, e := resource.Get(ctx, controlName, metav1.GetOptions{})
		return e == nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return resource
}

// Submit the conditional request only after two independent, authoritative
// reads. A committed request is separate from the observed workload result.
func patchIntent(ctx context.Context, observer, management dynamic.ResourceInterface, target, previous *unstructured.Unstructured, intent string) (*unstructured.Unstructured, error) {
	live, err := observer.Get(ctx, target.GetName(), metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if live == nil || live.GetKind() != "Application" || live.GetName() != target.GetName() ||
		live.GetNamespace() != target.GetNamespace() || live.GetUID() == "" || live.GetUID() != target.GetUID() ||
		live.GetGeneration() != target.GetGeneration() || live.GetDeletionTimestamp() != nil {
		return nil, errors.New("Application identity changed before command")
	}
	name := api.ControlName(live.GetUID())
	current, err := management.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if current == nil || current.GetKind() != "ApplicationControl" || current.GetNamespace() != systemNS ||
		current.GetName() != name || current.GetUID() != previous.GetUID() || current.GetUID() == "" ||
		current.GetResourceVersion() != previous.GetResourceVersion() || current.GetResourceVersion() == "" ||
		current.GetDeletionTimestamp() != nil || !reflect.DeepEqual(current.Object["spec"], previous.Object["spec"]) {
		return nil, errors.New("invalid or stale control identity")
	}
	ref, found, err := unstructured.NestedMap(current.Object, "spec", "applicationRef")
	if err != nil || !found || ref["uid"] != string(live.GetUID()) || ref["name"] != live.GetName() || ref["namespace"] != live.GetNamespace() {
		return nil, errors.New("unexpected binding")
	}
	if currentIntent, _, _ := unstructured.NestedString(current.Object, "spec", "intent"); currentIntent == intent {
		return current, nil
	}
	return submitIntent(ctx, management, current, intent)
}

func submitIntent(ctx context.Context, management dynamic.ResourceInterface, current *unstructured.Unstructured, intent string) (*unstructured.Unstructured, error) {
	ref, _, _ := unstructured.NestedMap(current.Object, "spec", "applicationRef")
	patch, err := json.Marshal([]map[string]any{
		{"op": "test", "path": "/metadata/uid", "value": current.GetUID()},
		{"op": "test", "path": "/metadata/resourceVersion", "value": current.GetResourceVersion()},
		{"op": "test", "path": "/spec/applicationRef", "value": ref},
		{"op": "replace", "path": "/spec/intent", "value": intent},
	})
	if err != nil {
		return nil, err
	}
	result, err := management.Patch(ctx, current.GetName(), types.JSONPatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, err
	}
	got, _, _ := unstructured.NestedString(result.Object, "spec", "intent")
	gotRef, _, _ := unstructured.NestedMap(result.Object, "spec", "applicationRef")
	if result.GetUID() != current.GetUID() || result.GetGeneration() <= current.GetGeneration() || got != intent || !reflect.DeepEqual(gotRef, ref) {
		return nil, errors.New("unexpected committed control revision")
	}
	return result, nil
}

func TestInternalService(t *testing.T) {
	admin, writer, app, initial := serviceFixture(t, "internal-service", 80, "nginx:latest")
	svc := waitService(t, admin, app, 80)
	waitEndpoints(t, admin, app, svc, 80)
	clientPod := newClientPod(t, admin, app)
	probe(t, app, clientPod, svc, "Welcome to nginx")
	ctx := t.Context()
	checkNewNamespace(t, admin, writer, app, svc)
	resource := managementResource(t, admin, app, "fixture-service-manager")
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	control, err := patchIntent(ctx, objects, resource, app, initial, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	depName, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	drained := func(ctx context.Context) (bool, error) {
		d, e := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, depName, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		if !metav1.IsControlledBy(d, app) || d.Spec.Replicas == nil || *d.Spec.Replicas != 0 || d.Status.Replicas != 0 || d.Status.ObservedGeneration != d.Generation {
			return false, nil
		}
		selector := metav1.FormatLabelSelector(d.Spec.Selector)
		sets, e := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil || len(sets.Items) == 0 {
			return false, e
		}
		for _, rs := range sets.Items {
			if !metav1.IsControlledBy(&rs, d) || rs.Spec.Replicas == nil || *rs.Spec.Replicas != 0 || rs.Status.Replicas != 0 {
				return false, nil
			}
		}
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil || len(pods.Items) != 0 {
			return false, e
		}
		slices, e := admin.DiscoveryV1().EndpointSlices(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: discoveryv1.LabelServiceName + "=" + svc.Name})
		if e != nil {
			return false, e
		}
		if len(slices.Items) == 0 {
			return false, nil
		}
		for _, slice := range slices.Items {
			if !metav1.IsControlledBy(&slice, svc) {
				return false, fmt.Errorf("unexpected EndpointSlice owner")
			}
			for _, ep := range slice.Endpoints {
				if ep.Conditions.Ready == nil || *ep.Conditions.Ready {
					return false, nil
				}
			}
		}
		return true, nil
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, drained)
	if err != nil {
		t.Fatalf("stop did not drain endpoints: %v", err)
	}
	stopped := waitService(t, admin, app, 80)
	sameAllocation(t, svc, stopped)
	if svc.ResourceVersion != stopped.ResourceVersion {
		t.Fatal("stop rewrote the Service")
	}
	// Observe activity between the drain snapshots, including a Pod that
	// might be created and removed before the next list.
	pods := admin.CoreV1().Pods(app.GetNamespace())
	options := metav1.ListOptions{LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String()}
	empty, err := pods.List(ctx, options)
	if err != nil || len(empty.Items) != 0 || empty.ResourceVersion == "" {
		t.Fatal("missing empty Pod list after drain", err)
	}
	options.ResourceVersion = empty.ResourceVersion
	activity, err := pods.Watch(ctx, options)
	if err != nil {
		t.Fatal(err)
	}
	defer activity.Stop()
	checkDrain := func() {
		t.Helper()
		if ok, err := drained(ctx); err != nil || !ok {
			t.Fatal("workload no longer drained", err)
		}
		select {
		case event, open := <-activity.ResultChan():
			t.Fatalf("unexpected Pod activity or closed watch: type=%s open=%t", event.Type, open)
		default:
		}
	}
	changed, err := writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"paas-engine/nginx-fixture:ports","port":8080}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Check the exact input pair after both the stopped edit and the start.
	waitServiceObservation := func(target *unstructured.Unstructured) {
		t.Helper()
		managers, err := admin.CoreV1().Pods(systemNS).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
		if err != nil || len(managers.Items) != 1 || len(managers.Items[0].Spec.Containers) != 1 || managers.Items[0].Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") {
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
	held := waitService(t, admin, changed, 8080)
	sameAllocation(t, svc, held)
	checkDrain()
	waitLifecycle(t, objects, changed, control, "False", "True")
	activity.Stop()
	runningControl, err := patchIntent(ctx, objects, resource, changed, control, "running")
	if err != nil {
		t.Fatal(err)
	}
	beforeRepair := waitService(t, admin, changed, 8080)
	sameAllocation(t, held, beforeRepair)
	if beforeRepair.ResourceVersion != held.ResourceVersion {
		t.Fatal("start rewrote the Service")
	}
	waitLifecycle(t, objects, changed, runningControl, "True", "False")
	waitEndpoints(t, admin, changed, beforeRepair, 8080)
	probe(t, changed, clientPod, beforeRepair, "old-port")
	// Exercise the Service watch with a
	// selector drift after the command, and require repair for the new pair.
	services := admin.CoreV1().Services(app.GetNamespace())
	_, err = services.Patch(ctx, svc.Name, types.MergePatchType, []byte(`{"spec":{"selector":{"app.kubernetes.io/managed-by":"fixture-drift"}},"metadata":{"annotations":{"example.test/user":"kept"}}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitServiceObservation(runningControl)
	current := waitService(t, admin, changed, 8080)
	sameAllocation(t, svc, current)
	if current.Annotations["example.test/user"] != "kept" {
		t.Fatal("selector repair lost unrelated annotation")
	}
	waitEndpoints(t, admin, changed, current, 8080)
	t.Logf("stop control=%s generation=%d start generation=%d edited application=%s generation=%d", control.GetUID(), control.GetGeneration(), runningControl.GetGeneration(), changed.GetUID(), changed.GetGeneration())
	t.Log("selected=1 executed=1 nginx:latest internal responses, zero owned Pods, endpoint drain, retained allocation and resumed HTTP verified")
}

func TestNamedTargetPortRollout(t *testing.T) {
	admin, writer, app, _ := serviceFixture(t, "named-service", 8080, "paas-engine/nginx-fixture:ports")
	svc := waitService(t, admin, app, 8080)
	waitEndpoints(t, admin, app, svc, 8080)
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
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	updated, err := objects.Patch(t.Context(), app.GetName(), types.MergePatchType, []byte(`{"spec":{"port":9090}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	next := waitService(t, admin, updated, 9090)
	sameAllocation(t, svc, next)
	waitEndpoints(t, admin, updated, next, 8080, 9090)
	probe(t, app, clientPod, next, "old-port", "new-port")
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := deployments.Get(ctx, depName, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		containers := d.Spec.Template.Spec.Containers
		return d.UID == before.UID && d.Generation > before.Generation && d.Status.ObservedGeneration == d.Generation &&
			d.Status.AvailableReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1 &&
			len(containers) == 1 && len(containers[0].Ports) == 1 && containers[0].Ports[0].ContainerPort == 9090, nil
	})
	if err != nil {
		t.Fatal("managed port rollout did not settle", err)
	}
	waitEndpoints(t, admin, updated, next, 9090)
	probe(t, updated, clientPod, next, "new-port")
	t.Logf("application generation=%d both named-port endpoints returned responses", updated.GetGeneration())

	// A new input generation with equivalent resources must not rewrite the
	// Service or roll the Deployment. Wait for a positive acknowledgement.
	steady, err := deployments.Get(t.Context(), depName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	equivalent, err := objects.Patch(t.Context(), app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"0.1"}}}}`), metav1.PatchOptions{})
	if err != nil || equivalent.GetGeneration() <= updated.GetGeneration() {
		t.Fatal("expected a new equivalent generation", err)
	}
	reconciliationObserver(t, admin)(equivalent, "deployment unchanged")
	unchanged := waitService(t, admin, equivalent, 9090)
	sameAllocation(t, next, unchanged)
	current, err := deployments.Get(t.Context(), depName, metav1.GetOptions{})
	if err != nil || current.Generation != steady.Generation || unchanged.ResourceVersion != next.ResourceVersion {
		t.Fatal("equivalent update rewrote the Service or rolled the Deployment")
	}

	// Remove only the route and wait for the worker template to converge.
	removed, err := objects.Patch(t.Context(), app.GetName(), types.JSONPatchType, []byte(`[{"op":"remove","path":"/spec/port"}]`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, err := deployments.Get(ctx, depName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if d.UID != before.UID || d.Generation <= steady.Generation || d.Status.ObservedGeneration != d.Generation ||
			d.Status.AvailableReplicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.Replicas != 1 ||
			len(d.Spec.Template.Spec.Containers) != 1 || len(d.Spec.Template.Spec.Containers[0].Ports) != 0 {
			return false, nil
		}
		_, err = admin.CoreV1().Services(app.GetNamespace()).Get(ctx, next.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		t.Fatal("route removal did not preserve the available workload", err)
	}
	t.Logf("selected=1 executed=1 application generation=%d route removed, Deployment still available", removed.GetGeneration())
}

func TestNewNamespace(t *testing.T) {
	admin, writer, app, control := serviceFixture(t, "namespace-check", 80, "nginx:latest")
	verifyRunning(t, admin, writer.Resource(apps).Namespace(app.GetNamespace()), app, control, 1)
	checkNewNamespace(t, admin, writer, app, waitService(t, admin, app, 80))
}

func checkNewNamespace(t *testing.T, admin *kubernetes.Clientset, writer dynamic.Interface, app *unstructured.Unstructured, svc *corev1.Service) {
	t.Helper()
	ctx := t.Context()
	// Give a second project the same Application name and independent control.
	otherNS := "service-isolation-" + app.GetName()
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
	other, err := writer.Resource(apps).Namespace(otherNS).Get(ctx, other.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	control := provisionControl(t, provision, other, "running")
	verifyRunning(t, admin, writer.Resource(apps).Namespace(otherNS), other, control, 1)
	otherService := waitService(t, admin, other, 80)
	if other.GetUID() == app.GetUID() || otherService.Spec.ClusterIP == svc.Spec.ClusterIP || otherService.Spec.Selector["paas.mhmirzaei.ir/application-uid"] != string(other.GetUID()) {
		t.Fatal("project Service identities overlap")
	}
	waitEndpoints(t, admin, other, otherService, 80)
	probe(t, other, newClientPod(t, admin, other), otherService, "Welcome to nginx")
}
