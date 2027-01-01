//go:build e2e

package e2e

import (
	"context"
	"reflect"
	"testing"
	"time"

	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
)

func TestDeploymentLifecycle(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, writer := clients(t)
	ctx := t.Context()
	app := createApplication(t, writer, "deployment-lifecycle")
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
	// A same-name Application in another project must own an independent workload.
	const otherNS = "deployment-isolation"
	if _, err := admin.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: otherNS}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	grantProject(t, admin, writer, otherNS)
	other := createApplicationIn(t, writer, app.GetName(), otherNS, nil)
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
	waitReconciled := reconciliationObserver(t, admin)
	otherDep := verifyRunning(t, admin, writer.Resource(apps).Namespace(otherNS), other, 1)
	if otherDep.UID == first.UID || otherDep.Name != first.Name || otherDep.Namespace != otherNS ||
		reflect.DeepEqual(otherDep.Spec.Selector, first.Spec.Selector) {
		t.Fatal("same-name workloads were not isolated")
	}
	if len(otherDep.Spec.Template.Spec.Containers[0].Ports) != 0 {
		t.Fatal("worker unexpectedly has a port")
	}
	serviceName, err := operator.ResourceName(other.GetName(), "service")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.CoreV1().Services(otherNS).Get(ctx, serviceName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("worker unexpectedly has a Service", err)
	}
	t.Logf("independent same-name worker in %s owns Deployment %s", otherNS, otherDep.UID)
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
