//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
	"os"
)

func TestDeploymentLifecycle(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	app := createApplication(t, provision, "deployment-lifecycle")
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	control := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": api.ControlName(app.GetUID()), "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": app.GetName(), "namespace": app.GetNamespace(), "uid": string(app.GetUID())}, "intent": "running"}}}
	if _, err := provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	deployments := admin.AppsV1().Deployments(app.GetNamespace())
	waitAvailable := func(image string) *appsv1.Deployment {
		t.Helper()
		var found *appsv1.Deployment
		err := wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
			d, e := deployments.Get(ctx, name, metav1.GetOptions{})
			if e != nil {
				return false, nil
			}
			found = d
			if len(d.Spec.Template.Spec.Containers) != 1 {
				return false, nil
			}
			resources := d.Spec.Template.Spec.Containers[0].Resources
			if resources.Requests.Cpu().MilliValue() != 100 || resources.Limits.Cpu().MilliValue() != 250 {
				return false, nil
			}
			return d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == 1 && d.Status.ReadyReplicas == 1 && d.Status.Replicas == 1 && d.Status.UpdatedReplicas == 1 && d.Spec.Template.Spec.Containers[0].Image == image, nil
		})
		if err != nil {
			t.Fatalf("deployment did not become available: %v", err)
		}
		return found
	}
	// A same-name Application in another project cannot inherit this control.
	const otherNS = "deployment-isolation"
	if _, err := admin.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: otherNS}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "fixture-provisioner"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{apps.Resource}, Verbs: []string{"create", "get", "delete"}}}}
	if _, err := admin.RbacV1().Roles(otherNS).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: role.Name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "Group", APIGroup: rbacv1.GroupName, Name: "paas-engine:provisioners"}}}
	if _, err := admin.RbacV1().RoleBindings(otherNS).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		_, e := provision.Resource(apps).Namespace(otherNS).Get(ctx, app.GetName(), metav1.GetOptions{})
		return apierrors.IsNotFound(e), nil
	}); err != nil {
		t.Fatal("other namespace provisioner grant missing")
	}
	other := createApplicationIn(t, provision, app.GetName(), otherNS)
	if other.GetUID() == app.GetUID() {
		t.Fatal("namespace identities collide")
	}
	first := waitAvailable("nginx")
	if owner := metav1.GetControllerOf(first); owner == nil || owner.UID != app.GetUID() {
		t.Fatal("wrong owner")
	}
	rs, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(first.Spec.Selector)})
	if err != nil || len(rs.Items) != 1 {
		t.Fatalf("initial ReplicaSets: %v", err)
	}
	initialRS := rs.Items[0].UID
	pods, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(first.Spec.Selector)})
	if err != nil || len(pods.Items) != 1 || pods.Items[0].Status.Phase != corev1.PodRunning || len(pods.Items[0].Status.ContainerStatuses) != 1 || pods.Items[0].Status.ContainerStatuses[0].ImageID == "" {
		t.Fatal("nginx Pod or runtime image identity missing")
	}
	t.Logf("initial Pod=%s runtimeImage=%s", pods.Items[0].UID, pods.Items[0].Status.ContainerStatuses[0].ImageID)

	// Equivalent quantities generate an Application event without changing the Pod template.
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("TEST_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	writer, err := dynamic.NewForConfig(actorConfig(t, cfg, "configuration-writers"))
	if err != nil {
		t.Fatal(err)
	}
	// A no-op needs a positive acknowledgement for each generation; a
	// quiet Deployment alone may mean the controller has not run yet.
	managers, err := admin.CoreV1().Pods(systemNS).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
	if err != nil || len(managers.Items) != 1 || managers.Items[0].Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") {
		t.Fatal("cannot verify the installed operator image")
	}
	waitReconciled := func(target *unstructured.Unstructured, message string) {
		t.Helper()
		err := wait.PollUntilContextTimeout(ctx, time.Second, 45*time.Second, true, func(ctx context.Context) (bool, error) {
			data, e := admin.CoreV1().Pods(systemNS).GetLogs(managers.Items[0].Name, &corev1.PodLogOptions{TailLines: ptr(int64(300))}).DoRaw(ctx)
			if e != nil {
				return false, e
			}
			for _, line := range strings.Split(string(data), "\n") {
				var record struct {
					Msg, Namespace, Application string
					Generation                  int64
				}
				if json.Unmarshal([]byte(line), &record) == nil && record.Msg == message && record.Namespace == target.GetNamespace() && record.Application == target.GetName() && record.Generation == target.GetGeneration() {
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			t.Fatalf("no reconciliation evidence for %s/%s: %v", target.GetNamespace(), target.GetName(), err)
		}
	}
	waitReconciled(other, "control missing")
	uncontrolled, err := admin.AppsV1().Deployments(otherNS).List(ctx, metav1.ListOptions{})
	if err != nil || len(uncontrolled.Items) != 0 {
		t.Fatal("unexpected Deployment in uncontrolled namespace")
	}
	otherPods, err := admin.CoreV1().Pods(otherNS).List(ctx, metav1.ListOptions{})
	if err != nil || len(otherPods.Items) != 0 {
		t.Fatal("unexpected Pod in uncontrolled namespace")
	}
	t.Logf("missing control reconciled without a workload in %s", otherNS)
	for _, cpu := range []string{"0.1", "100m"} {
		changed, err := writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"`+cpu+`"}}}}`), metav1.PatchOptions{})
		if err != nil {
			t.Fatal("equivalent configuration patch denied")
		}
		waitReconciled(changed, "deployment unchanged")
		t.Logf("unchanged Deployment reconciled application generation=%d", changed.GetGeneration())
	}
	stable, err := deployments.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rs, err = admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(first.Spec.Selector)})
	if err != nil || len(rs.Items) != 1 || rs.Items[0].UID != initialRS || stable.ResourceVersion != first.ResourceVersion || !reflect.DeepEqual(stable.Spec.Template, first.Spec.Template) {
		t.Fatal("equivalent update caused workload write or rollout")
	}
	if _, err = writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"nginx:stable","port":8080}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	updated := waitAvailable("nginx:stable")
	ports := updated.Spec.Template.Spec.Containers[0].Ports
	if updated.UID != first.UID || !reflect.DeepEqual(updated.Spec.Selector, first.Spec.Selector) {
		t.Fatal("update changed Deployment identity or selector")
	}
	if len(ports) != 1 || ports[0].Name != "app" || ports[0].ContainerPort != 8080 || ports[0].Protocol != corev1.ProtocolTCP {
		t.Fatal("the available Deployment did not expose the requested named TCP port")
	}
	t.Logf("available generation=%d port=%s:%d", updated.Generation, ports[0].Name, ports[0].ContainerPort)
	// A resource request too large for any test node leaves the old Pod available,
	// then a valid request recovers the same Deployment.
	if _, err = writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"1000000"},"limits":{"cpu":"1000000"}}}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 3*time.Minute, true, func(ctx context.Context) (bool, error) {
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(first.Spec.Selector)})
		if e != nil {
			return false, e
		}
		for _, pod := range pods.Items {
			for _, condition := range pod.Status.Conditions {
				if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse && condition.Reason == "Unschedulable" {
					return true, nil
				}
			}
		}
		return false, nil
	})
	if err != nil {
		t.Fatalf("did not observe unschedulable Pod: %v", err)
	}
	stalled, err := deployments.Get(ctx, name, metav1.GetOptions{})
	if err != nil || stalled.Status.AvailableReplicas < 1 {
		t.Fatal("scheduling failure did not preserve available capacity")
	}
	if _, err = writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"100m"},"limits":{"cpu":"250m"}}}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	recovered := waitAvailable("nginx:stable")
	if recovered.Generation <= stalled.Generation {
		t.Fatal("did not observe the recovered Deployment generation")
	}
	recoveredPods, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(recovered.Spec.Selector)})
	if err != nil {
		t.Fatal("read recovered Pods")
	}
	var ready int
	for _, pod := range recoveredPods.Items {
		if pod.DeletionTimestamp != nil || len(pod.Spec.Containers) != 1 || len(pod.Status.ContainerStatuses) != 1 || !pod.Status.ContainerStatuses[0].Ready {
			continue
		}
		c := pod.Spec.Containers[0]
		if c.Image == "nginx:stable" && c.Resources.Requests.Cpu().MilliValue() == 100 && c.Resources.Limits.Cpu().MilliValue() == 250 && pod.Status.ContainerStatuses[0].ImageID != "" {
			ready++
			t.Logf("recovered generation=%d pod=%s imageID=%s", recovered.Generation, pod.UID, pod.Status.ContainerStatuses[0].ImageID)
		}
	}
	if ready != 1 {
		t.Fatal("missing recovered Pod at the corrected resource target")
	}
	if recovered.UID != first.UID {
		t.Fatal("recovery changed Deployment identity")
	}
	rs, err = admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(first.Spec.Selector)})
	if err != nil || len(rs.Items) < 2 {
		t.Fatal("updated ReplicaSet missing")
	}
	t.Logf("selected=1 executed=1 deployment=%s initialReplicaSet=%s replicasets=%d selector=%v", first.UID, initialRS, len(rs.Items), first.Spec.Selector.MatchLabels)
}
