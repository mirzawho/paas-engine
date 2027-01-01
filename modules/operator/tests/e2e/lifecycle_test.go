//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

func waitLifecycle(t *testing.T, objects dynamic.ResourceInterface, app *unstructured.Unstructured, ready, stopped string, reason ...string) api.ApplicationStatus {
	t.Helper()
	var observed api.Application
	err := wait.PollUntilContextTimeout(t.Context(), 250*time.Millisecond, 2*time.Minute, true, func(ctx context.Context) (bool, error) {
		live, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if live.GetUID() != app.GetUID() || live.GetGeneration() != app.GetGeneration() || !reflect.DeepEqual(live.Object["spec"], app.Object["spec"]) {
			return false, errors.New("Application identity or spec changed")
		}
		observed = api.Application{}
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(live.Object, &observed); err != nil {
			return false, err
		}
		status := observed.Status
		if status.ObservedGeneration != app.GetGeneration() {
			return false, nil
		}
		if status.Replicas == nil || observed.Spec.Replicas == nil ||
			(ready == "True" && *status.Replicas != *observed.Spec.Replicas) ||
			(stopped == "True" && (*status.Replicas != 0 || *observed.Spec.Replicas != 0)) {
			return false, nil
		}
		for kind, want := range map[string]string{"Ready": ready, "Stopped": stopped} {
			condition := meta.FindStatusCondition(status.Conditions, kind)
			if condition == nil || condition.ObservedGeneration != app.GetGeneration() || condition.LastTransitionTime.IsZero() {
				return false, nil
			}
			if want == "False" && condition.Status == metav1.ConditionTrue {
				return false, fmt.Errorf("unexpected current %s=True", kind)
			}
			if string(condition.Status) != want {
				return false, nil
			}
		}
		return len(reason) == 0 || meta.FindStatusCondition(status.Conditions, "Ready").Reason == reason[0], nil
	})
	if err != nil {
		t.Fatalf("Application generation %d did not report current Ready=%s Stopped=%s: %v", app.GetGeneration(), ready, stopped, err)
	}
	t.Logf("application=%s generation=%d observedReplicas=%d Ready=%s reason=%s Stopped=%s transition=%s", app.GetUID(), app.GetGeneration(),
		*observed.Status.Replicas, ready, meta.FindStatusCondition(observed.Status.Conditions, "Ready").Reason, stopped, meta.FindStatusCondition(observed.Status.Conditions, "Stopped").LastTransitionTime)
	return observed.Status
}

func scaleApplication(t *testing.T, objects dynamic.ResourceInterface, app *unstructured.Unstructured, count int32) *unstructured.Unstructured {
	t.Helper()
	scaler := fixtureUser(t, "scaler").Resource(apps).Namespace(app.GetNamespace())
	next, err := patchScale(t.Context(), objects, scaler, app, count)
	if err != nil {
		t.Fatal("conditional scale failed", err)
	}
	t.Logf("requested replicas=%d Application=%s generation=%d", count, next.GetUID(), next.GetGeneration())
	return next
}

// Read the target before the conditional subresource write. A concurrent
// status update may change the resource version, but never retry a new spec.
func patchScale(ctx context.Context, observer, scaler dynamic.ResourceInterface, app *unstructured.Unstructured, count int32) (*unstructured.Unstructured, error) {
	for range 5 {
		live, err := observer.Get(ctx, app.GetName(), metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		if live == nil || live.GetKind() != "Application" || live.GetName() != app.GetName() ||
			live.GetNamespace() != app.GetNamespace() || live.GetUID() == "" || live.GetUID() != app.GetUID() ||
			live.GetGeneration() != app.GetGeneration() || live.GetResourceVersion() == "" || live.GetDeletionTimestamp() != nil {
			return nil, errors.New("invalid or stale Application identity")
		}
		previous, found, err := unstructured.NestedInt64(live.Object, "spec", "replicas")
		if err != nil || !found {
			return nil, errors.New("missing stored replica count")
		}
		if previous == int64(count) {
			return live, nil
		}
		patch := fmt.Sprintf(`[{"op":"test","path":"/metadata/uid","value":%q},{"op":"test","path":"/metadata/resourceVersion","value":%q},{"op":"add","path":"/spec/replicas","value":%d}]`, live.GetUID(), live.GetResourceVersion(), count)
		result, err := scaler.Patch(ctx, live.GetName(), types.JSONPatchType, []byte(patch), metav1.PatchOptions{}, "scale")
		if apierrors.IsConflict(err) || apierrors.IsInvalid(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if result.GetUID() != live.GetUID() {
			return nil, errors.New("scale changed Application identity")
		}
		next, err := observer.Get(ctx, live.GetName(), metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		got, found, err := unstructured.NestedInt64(next.Object, "spec", "replicas")
		if err != nil || !found || got != int64(count) || next.GetUID() != live.GetUID() || next.GetGeneration() != live.GetGeneration()+1 {
			return nil, errors.New("unexpected Application after scale")
		}
		return next, nil
	}
	return nil, errors.New("scale precondition retries exhausted")
}

func patchConfiguration(t *testing.T, objects dynamic.ResourceInterface, app *unstructured.Unstructured, patch string) *unstructured.Unstructured {
	t.Helper()
	next, err := objects.Patch(t.Context(), app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil || next.GetUID() != app.GetUID() {
		t.Fatal("configuration write failed", err)
	}
	return next
}

func currentDeployment(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) *appsv1.Deployment {
	t.Helper()
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	d, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil || !metav1.IsControlledBy(d, app) || d.DeletionTimestamp != nil {
		t.Fatal("missing owned Deployment", err)
	}
	return d
}

func rolloutPods(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) *corev1.PodList {
	t.Helper()
	selector := labels.Set{"paas.mhmirzaei.ir/application-uid": string(app.GetUID())}
	list, err := admin.CoreV1().Pods(app.GetNamespace()).List(t.Context(), metav1.ListOptions{LabelSelector: selector.String()})
	if err != nil {
		t.Fatal("list Application Pods", err)
	}
	return list
}

// Sum the resource requests on scheduled, non-terminal Pods, including
// terminating ones. The cluster may have unrelated workloads in the same
// namespace, so account for this Application's requests separately.
func scheduledRequests(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) (int64, int64) {
	t.Helper()
	var cpu, memory int64
	for _, pod := range rolloutPods(t, admin, app).Items {
		if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		for _, c := range pod.Spec.Containers {
			cpu += c.Resources.Requests.Cpu().MilliValue()
			memory += c.Resources.Requests.Memory().Value()
		}
	}
	t.Logf("application=%s scheduled requests cpu=%dm memory=%d bytes", app.GetUID(), cpu, memory)
	return cpu, memory
}

func verifyRunning(t *testing.T, admin *kubernetes.Clientset, objects dynamic.ResourceInterface, app *unstructured.Unstructured, count int32) *appsv1.Deployment {
	t.Helper()
	waitLifecycle(t, objects, app, "True", "False")
	d := currentDeployment(t, admin, app)
	if d.Spec.Replicas == nil || *d.Spec.Replicas != count || d.Status.ObservedGeneration != d.Generation ||
		d.Status.Replicas != count || d.Status.UpdatedReplicas != count || d.Status.AvailableReplicas != count || d.Status.ReadyReplicas != count {
		t.Fatal("current Deployment has not converged")
	}
	var desired api.Application
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(app.Object, &desired); err != nil {
		t.Fatal(err)
	}
	var target types.UID
	var active int32
	for _, pod := range rolloutPods(t, admin, app).Items {
		if pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		rsRef := metav1.GetControllerOf(&pod)
		if rsRef == nil || rsRef.Kind != "ReplicaSet" || len(pod.Spec.Containers) != 1 || len(pod.Status.ContainerStatuses) != 1 || !podReadyCondition(&pod) {
			t.Fatal("unexpected active workload Pod")
		}
		rs, err := admin.AppsV1().ReplicaSets(pod.Namespace).Get(t.Context(), rsRef.Name, metav1.GetOptions{})
		if err != nil || !metav1.IsControlledBy(rs, d) || rs.UID != rsRef.UID || (target != "" && target != rs.UID) {
			t.Fatal("active Pod belongs to an obsolete or foreign revision", err)
		}
		target = rs.UID
		template := rs.Spec.Template.DeepCopy()
		delete(template.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
		if !equality.Semantic.DeepEqual(*template, d.Spec.Template) {
			t.Fatal("active ReplicaSet template does not match the Deployment")
		}
		c := pod.Spec.Containers[0]
		if c.Image != desired.Spec.Image || pod.Status.ContainerStatuses[0].ImageID == "" {
			t.Fatal("Pod does not run the requested image")
		}
		if desired.Spec.Probe != nil && desired.Spec.Probe.Readiness != nil &&
			(c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != desired.Spec.Probe.Readiness.Path) {
			t.Fatal("Pod does not use the requested readiness probe")
		}
		for _, v := range []struct {
			actual *resource.Quantity
			want   string
		}{
			{c.Resources.Requests.Cpu(), desired.Spec.Resources.Requests.CPU},
			{c.Resources.Requests.Memory(), desired.Spec.Resources.Requests.Memory},
			{c.Resources.Limits.Cpu(), desired.Spec.Resources.Limits.CPU},
			{c.Resources.Limits.Memory(), desired.Spec.Resources.Limits.Memory},
		} {
			if v.actual.Cmp(resource.MustParse(v.want)) != 0 {
				t.Fatal("per-replica quantities differ from the current Application")
			}
		}
		active++
		t.Logf("deployment=%s observed=%d replicaSet=%s pod=%s imageID=%s requests=%s/%s", d.UID, d.Status.ObservedGeneration, rs.UID, pod.UID, pod.Status.ContainerStatuses[0].ImageID, c.Resources.Requests.Cpu(), c.Resources.Requests.Memory())
	}
	if active != count {
		t.Fatal("unexpected number of current Pods", active)
	}
	if err := wait.PollUntilContextTimeout(t.Context(), 250*time.Millisecond, time.Minute, true, func(context.Context) (bool, error) {
		return len(rolloutPods(t, admin, app).Items) == int(count), nil
	}); err != nil {
		t.Fatal("surplus Pods did not finish terminating", err)
	}
	cpu, memory := scheduledRequests(t, admin, app)
	if cpu != int64(count)*d.Spec.Template.Spec.Containers[0].Resources.Requests.Cpu().MilliValue() ||
		memory != int64(count)*d.Spec.Template.Spec.Containers[0].Resources.Requests.Memory().Value() {
		t.Fatal("unexpected scheduled requests for converged capacity")
	}
	return d
}

func TestReplicaScaling(t *testing.T) {
	admin, writer, app := serviceFixture(t, "replica-scaling", 80, fixtureNginx)
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	first := verifyRunning(t, admin, objects, app, 1)
	if count, found, err := unstructured.NestedInt64(app.Object, "spec", "replicas"); err != nil || !found || count != 1 {
		t.Fatal("omitted count did not default to one")
	}
	service := waitService(t, admin, app, 80)
	rs := metav1.GetControllerOf(readyDeploymentPod(t, admin, first)).UID
	checkScale := func(count int32) {
		t.Helper()
		current, err := fixtureUser(t, "scaler").Resource(apps).Namespace(app.GetNamespace()).Get(t.Context(), app.GetName(), metav1.GetOptions{}, "scale")
		if err != nil {
			t.Fatal(err)
		}
		// Scale serializes typed zero with omitempty on both count fields.
		var scale autoscalingv1.Scale
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(current.Object, &scale); err != nil {
			t.Fatal(err)
		}
		if scale.UID != app.GetUID() || scale.Spec.Replicas != count || scale.Status.Replicas != count {
			t.Fatal("Scale did not report desired and actual counts", scale.Spec.Replicas, scale.Status.Replicas)
		}
		t.Logf("Scale desired=%d observed=%d", scale.Spec.Replicas, scale.Status.Replicas)
	}
	verifyScale := func(count int32) {
		t.Helper()
		d := verifyRunning(t, admin, objects, app, count)
		checkScale(count)
		if d.UID != first.UID || !equality.Semantic.DeepEqual(d.Spec.Template, first.Spec.Template) ||
			!reflect.DeepEqual(d.Spec.Selector, first.Spec.Selector) || metav1.GetControllerOf(readyDeploymentPod(t, admin, d)).UID != rs {
			t.Fatal("scaling replaced the Deployment, selector, template or ReplicaSet")
		}
		current := waitService(t, admin, app, 80)
		sameAllocation(t, service, current)
		if current.ResourceVersion != service.ResourceVersion {
			t.Fatal("scaling rewrote the Service")
		}
	}
	app = scaleApplication(t, objects, app, 2)
	verifyScale(2)
	app = scaleApplication(t, objects, app, 3)
	verifyScale(3)
	app = scaleApplication(t, objects, app, 0)
	waitLifecycle(t, objects, app, "False", "True")
	verifyDrain(t, admin, app, service)
	checkScale(0)
	if held := currentDeployment(t, admin, app); held.UID != first.UID || !equality.Semantic.DeepEqual(held.Spec.Template, first.Spec.Template) || !reflect.DeepEqual(held.Spec.Selector, first.Spec.Selector) {
		t.Fatal("zero scale replaced the Deployment, selector or template")
	}
	app = scaleApplication(t, objects, app, 1)
	verifyScale(1)
	// A direct child scale cannot alter the parent or seed a new revision.
	drift, err := admin.AppsV1().Deployments(app.GetNamespace()).Patch(t.Context(), first.Name, types.MergePatchType,
		[]byte(`{"spec":{"replicas":2}}`), metav1.PatchOptions{}, "scale")
	if err != nil {
		t.Fatal("inject running scale drift", err)
	}
	if err := wait.PollUntilContextTimeout(t.Context(), 250*time.Millisecond, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, first.Name, metav1.GetOptions{})
		return err == nil && d.UID == first.UID && d.Generation > drift.Generation && d.Status.ObservedGeneration == d.Generation &&
			d.Spec.Replicas != nil && *d.Spec.Replicas == 1 && d.Status.Replicas == 1, err
	}); err != nil {
		t.Fatal("running scale drift was not corrected", err)
	}
	verifyScale(1)

	// Reserve scheduler capacity with a sleeping fixture. No synthetic CPU
	// load is needed, and releasing it must recover the same generation.
	ctx := t.Context()
	nodes, err := admin.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil || len(nodes.Items) != 1 {
		t.Fatal("expected a single disposable node", err)
	}
	node := nodes.Items[0]
	pods, err := admin.CoreV1().Pods("").List(ctx, metav1.ListOptions{FieldSelector: "spec.nodeName=" + node.Name})
	if err != nil {
		t.Fatal(err)
	}
	available := node.Status.Allocatable.Cpu().MilliValue()
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		for _, c := range pod.Spec.Containers {
			available -= c.Resources.Requests.Cpu().MilliValue()
		}
		available -= pod.Spec.Overhead.Cpu().MilliValue()
	}
	reservation := available - 50
	if reservation < 100 {
		t.Fatal("too little scheduler capacity for the scaling fixture")
	}
	requests := corev1.ResourceList{corev1.ResourceCPU: *resource.NewMilliQuantity(reservation, resource.DecimalSI), corev1.ResourceMemory: resource.MustParse("16Mi")}
	fixture := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "scaling-reservation", Namespace: app.GetNamespace()}, Spec: corev1.PodSpec{
		AutomountServiceAccountToken: ptr(false), TerminationGracePeriodSeconds: ptr(int64(2)),
		Containers: []corev1.Container{{Name: "reserve", Image: fixtureNginx, Command: []string{"sleep", "180"}, Resources: corev1.ResourceRequirements{Requests: requests, Limits: requests}}},
	}}
	projectPods := admin.CoreV1().Pods(app.GetNamespace())
	hold, err := projectPods.Create(ctx, fixture, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	release := func(ctx context.Context) error {
		return projectPods.Delete(ctx, hold.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &hold.UID}})
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := release(ctx); err != nil && !apierrors.IsNotFound(err) {
			t.Error("reservation cleanup failed", err)
		}
	})
	err = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		p, err := projectPods.Get(ctx, hold.Name, metav1.GetOptions{})
		return err == nil && p.UID == hold.UID && p.Spec.NodeName == node.Name, err
	})
	if err != nil {
		t.Fatal("capacity reservation unavailable", err)
	}
	app = scaleApplication(t, objects, app, 3)
	err = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(context.Context) (bool, error) {
		for _, pod := range rolloutPods(t, admin, app).Items {
			for _, cond := range pod.Status.Conditions {
				if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse && cond.Reason == "Unschedulable" {
					t.Logf("generation=%d pod=%s unschedulable with %dm reserved", app.GetGeneration(), pod.UID, reservation)
					return true, nil
				}
			}
		}
		return false, nil
	})
	if err != nil {
		t.Fatal("missing unschedulable Pod", err)
	}
	waitLifecycle(t, objects, app, "False", "False", "Unschedulable")
	blocked := currentDeployment(t, admin, app)
	if *blocked.Spec.Replicas != 3 || blocked.Status.AvailableReplicas == 0 {
		t.Fatal("capacity shortage changed the desired count or removed the previous capacity")
	}
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	verifyScale(3)
	app = scaleApplication(t, objects, app, 1)
	verifyScale(1)
	t.Log("selected=1 executed=1 1→2→3→0→1 and recovery from unschedulable scale-up verified")
}

// Inject failures only on the observer read. A scale request must not
// reach the real patch endpoint for any of these results.
type observerResponse struct {
	dynamic.ResourceInterface
	result *unstructured.Unstructured
	err    error
}

func (o observerResponse) Get(context.Context, string, metav1.GetOptions, ...string) (*unstructured.Unstructured, error) {
	return o.result, o.err
}

type patchCounter struct {
	dynamic.ResourceInterface
	calls int
}

func (c *patchCounter) Patch(ctx context.Context, name string, kind types.PatchType, data []byte, opts metav1.PatchOptions, subresources ...string) (*unstructured.Unstructured, error) {
	c.calls++
	return c.ResourceInterface.Patch(ctx, name, kind, data, opts, subresources...)
}

func verifyCommandGuards(t *testing.T, app *unstructured.Unstructured, scaler dynamic.ResourceInterface) {
	t.Helper()
	counter := &patchCounter{ResourceInterface: scaler}
	wrong := app.DeepCopy()
	wrong.SetUID("different-instance")
	for name, observer := range map[string]observerResponse{
		"failed":     {err: errors.New("unavailable")},
		"empty":      {},
		"ambiguous":  {result: &unstructured.Unstructured{Object: map[string]any{"kind": "ApplicationList", "items": []any{app.Object, wrong.Object}}}},
		"mismatched": {result: wrong},
	} {
		if _, err := patchScale(t.Context(), observer, counter, app, 1); err == nil || counter.calls != 0 {
			t.Fatal("scale request after invalid Application read", name)
		}
	}
}

func restartManager(t *testing.T, admin *kubernetes.Clientset) {
	t.Helper()
	ctx := t.Context()
	old := managerPod(t, admin)
	if len(old.Spec.Containers) != 1 || old.Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") || old.Spec.ServiceAccountName != serviceAccount || old.UID == "" {
		t.Fatal("unexpected installed manager identity")
	}
	pods := admin.CoreV1().Pods(systemNS)
	if err := pods.Delete(ctx, old.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &old.UID}}); err != nil {
		t.Fatal("restart test manager", err)
	}
	err := wait.PollUntilContextTimeout(ctx, time.Second, 90*time.Second, true, func(ctx context.Context) (bool, error) {
		list, err := pods.List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
		if err != nil || len(list.Items) != 1 {
			return false, err
		}
		p := &list.Items[0]
		if p.UID == old.UID || p.DeletionTimestamp != nil || !podReadyCondition(p) {
			return false, nil
		}
		if len(p.Spec.Containers) != 1 || p.Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") || p.Spec.ServiceAccountName != serviceAccount {
			return false, errors.New("manager replacement changed identity")
		}
		t.Logf("manager restarted oldPod=%s newPod=%s", old.UID, p.UID)
		return true, nil
	})
	if err != nil {
		t.Fatal("manager restart did not recover", err)
	}
}

func verifyAbsent(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) {
	t.Helper()
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	d, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(t.Context(), name, metav1.GetOptions{})
	if !apierrors.IsNotFound(err) && (err != nil || !metav1.IsControlledBy(d, app) || d.Spec.Replicas == nil ||
		*d.Spec.Replicas != 0 || d.Status.Replicas != 0 || d.Status.ObservedGeneration != d.Generation) {
		t.Fatal("initially stopped Application has an active or unverified Deployment", err)
	}
	if len(rolloutPods(t, admin, app).Items) != 0 {
		t.Fatal("unexpected Pods before start")
	}
}

// Confirm drain using the entire owner chain and the scheduler's live
// allocation inputs. Include terminating Pods in the request accounting.
func verifyDrain(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured, service *corev1.Service) {
	t.Helper()
	d := currentDeployment(t, admin, app)
	if d.Spec.Replicas == nil || *d.Spec.Replicas != 0 || d.Status.ObservedGeneration != d.Generation || d.Status.Replicas != 0 {
		t.Fatal("Deployment has not observed zero replicas")
	}
	sets, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	owned := map[types.UID]bool{}
	for _, rs := range sets.Items {
		if !metav1.IsControlledBy(&rs, d) {
			continue
		}
		if rs.Spec.Replicas == nil || *rs.Spec.Replicas != 0 || rs.Status.Replicas != 0 || rs.Generation != rs.Status.ObservedGeneration {
			t.Fatal("owned ReplicaSet has not drained")
		}
		owned[rs.UID] = true
	}
	if len(owned) == 0 {
		t.Fatal("missing retained ReplicaSet history")
	}
	pods, err := admin.CoreV1().Pods(app.GetNamespace()).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, pod := range pods.Items {
		if owner := metav1.GetControllerOf(&pod); owner != nil && owned[owner.UID] {
			t.Fatal("owned Pod still exists after Stopped=True")
		}
	}
	if len(rolloutPods(t, admin, app).Items) != 0 {
		t.Fatal("remaining Pods with Application selector")
	}
	sameAllocation(t, service, waitService(t, admin, app, 80))
	waitEndpoints(t, admin, app, service)
	if cpu, memory := scheduledRequests(t, admin, app); cpu != 0 || memory != 0 {
		t.Fatal("scheduled requests remain after drain")
	}
	t.Logf("drained deployment=%s generation=%d replicaSets=%d ownedPods=0 service=%s", d.UID, d.Generation, len(owned), service.UID)
}

// Observe the exact running container's exit and subsequent Pod creations.
// Starting the watch from a pre-stop list catches transient revisions that
// could otherwise disappear before a post-restart list or Ready check.
func watchDrain(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured, old *corev1.Pod) func(*appsv1.Deployment) {
	t.Helper()
	before := rolloutPods(t, admin, app)
	if before.ResourceVersion == "" || len(old.Status.ContainerStatuses) != 1 || old.Status.ContainerStatuses[0].ContainerID == "" {
		t.Fatal("missing pre-stop workload identity")
	}
	remaining := map[types.UID]bool{}
	for _, pod := range before.Items {
		remaining[pod.UID] = true
	}
	if !remaining[old.UID] {
		t.Fatal("expected current Pod in the pre-stop list")
	}
	stream, err := admin.CoreV1().Pods(app.GetNamespace()).Watch(t.Context(), metav1.ListOptions{
		LabelSelector:   labels.Set{"paas.mhmirzaei.ir/application-uid": string(app.GetUID())}.String(),
		ResourceVersion: before.ResourceVersion,
	})
	if err != nil {
		t.Fatal("watch before stop", err)
	}
	t.Cleanup(stream.Stop)
	return func(resumed *appsv1.Deployment) {
		t.Helper()
		defer stream.Stop()
		want := map[types.UID]bool{}
		if resumed != nil {
			for _, pod := range rolloutPods(t, admin, app).Items {
				want[pod.UID] = true
			}
			if len(want) != int(*resumed.Spec.Replicas) {
				t.Fatal("unexpected resumed Pod count")
			}
		}
		timer := time.NewTimer(45 * time.Second)
		defer timer.Stop()
		graceful := false
		for len(remaining) != 0 || len(want) != 0 {
			select {
			case <-timer.C:
				t.Fatal("missing drain or resumption events")
			case event, ok := <-stream.ResultChan():
				if !ok || event.Type == watch.Error {
					t.Fatal("Pod watch ended before the transition was observed")
				}
				pod, ok := event.Object.(*corev1.Pod)
				if !ok {
					t.Fatal("unexpected Pod watch object")
				}
				if pod.UID == old.UID && pod.DeletionTimestamp != nil && len(pod.Status.ContainerStatuses) == 1 {
					if term := pod.Status.ContainerStatuses[0].State.Terminated; term != nil {
						if term.ContainerID != old.Status.ContainerStatuses[0].ContainerID || term.ExitCode != 0 || term.Message != "graceful-nginx-exit" {
							t.Fatal("missing graceful nginx exit marker or successful exit")
						}
						graceful = true
					}
				}
				switch event.Type {
				case watch.Deleted:
					delete(remaining, pod.UID)
				case watch.Added:
					if len(remaining) != 0 || !want[pod.UID] || len(pod.Spec.Containers) != 1 {
						t.Fatalf("premature or stale Pod activation uid=%s oldRemaining=%d", pod.UID, len(remaining))
					}
					got, target := pod.Spec.Containers[0], resumed.Spec.Template.Spec.Containers[0]
					if got.Image != target.Image || !equality.Semantic.DeepEqual(got.Resources, target.Resources) || !equality.Semantic.DeepEqual(got.ReadinessProbe, target.ReadinessProbe) {
						t.Fatal("Pod activated with obsolete image or resources")
					}
					delete(want, pod.UID)
				}
			}
		}
		if !graceful {
			t.Fatal("missing graceful shutdown evidence for the original container")
		}
		t.Logf("graceful nginx exit Pod=%s code=0 and drain observed", old.UID)
	}
}

func TestApplicationStopStart(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, writer := clients(t)
	ctx := t.Context()
	if manager := managerPod(t, admin); len(manager.Spec.Containers) != 1 || manager.Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") {
		t.Fatal("installed operator image does not match fixture")
	}
	// Begin before creation so a transient Pod cannot escape observation.
	pods := admin.CoreV1().Pods("project-demo")
	empty, err := pods.List(ctx, metav1.ListOptions{})
	if err != nil || empty.ResourceVersion == "" {
		t.Fatal("missing pre-create Pod inventory", err)
	}
	activity, err := pods.Watch(ctx, metav1.ListOptions{ResourceVersion: empty.ResourceVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer activity.Stop()
	app := createApplicationIn(t, writer, "native-lifecycle", "project-demo", map[string]any{
		"image": "paas-engine/drain-fixture:v1", "port": int64(80), "replicas": int64(0),
	})
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	scaler := fixtureUser(t, "scaler").Resource(apps).Namespace(app.GetNamespace())
	verifyCommandGuards(t, app, scaler)
	stopped := waitLifecycle(t, objects, app, "False", "True")
	service := waitService(t, admin, app, 80)
	verifyAbsent(t, admin, app)
	restartManager(t, admin)
	app = patchConfiguration(t, objects, app, `{"spec":{"resources":{"requests":{"cpu":"0.1"}}}}`)
	after := waitLifecycle(t, objects, app, "False", "True")
	if !meta.FindStatusCondition(stopped.Conditions, "Stopped").LastTransitionTime.Equal(&meta.FindStatusCondition(after.Conditions, "Stopped").LastTransitionTime) {
		t.Fatal("stopped edit changed the transition timestamp")
	}
	// Reapply the same full configuration using only the writer's patch
	// permission. Zero and both condition times must hold.
	sameSpec, err := json.Marshal(map[string]any{"spec": app.Object["spec"]})
	if err != nil {
		t.Fatal(err)
	}
	reapplied := patchConfiguration(t, objects, app, string(sameSpec))
	if reapplied.GetGeneration() != app.GetGeneration() {
		t.Fatal("identical configuration changed the Application generation")
	}
	if status := waitLifecycle(t, objects, reapplied, "False", "True"); !equality.Semantic.DeepEqual(after, status) {
		t.Fatal("identical configuration changed the stopped observation")
	}
	repeated := scaleApplication(t, objects, app, 0)
	if repeated.GetGeneration() != app.GetGeneration() {
		t.Fatal("repeated stop changed the Application")
	}
	verifyAbsent(t, admin, app)
	for checking := true; checking; {
		select {
		case event, open := <-activity.ResultChan():
			pod, ok := event.Object.(*corev1.Pod)
			if !open || !ok || event.Type == watch.Error || pod.Labels["paas.mhmirzaei.ir/application-uid"] == string(app.GetUID()) {
				t.Fatalf("unexpected Pod activity before start: type=%s open=%t", event.Type, open)
			}
		default:
			checking = false
		}
	}
	activity.Stop()
	previous := repeated
	app = scaleApplication(t, objects, app, 1)
	if _, err := scaler.Patch(ctx, app.GetName(), types.JSONPatchType,
		[]byte(fmt.Sprintf(`[{"op":"test","path":"/metadata/resourceVersion","value":%q},{"op":"add","path":"/spec/replicas","value":0}]`, previous.GetResourceVersion())), metav1.PatchOptions{}, "scale"); err == nil {
		t.Fatal("stale scale succeeded")
	}
	initial := verifyRunning(t, admin, objects, app, 1)
	sameAllocation(t, service, waitService(t, admin, app, 80))
	old := readyDeploymentPod(t, admin, initial)
	writerClient, err := kubernetes.NewForConfig(actorConfig(t, fixtureConfig(t), "writer"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writerClient.AppsV1().Deployments(app.GetNamespace()).Patch(ctx, initial.Name, types.MergePatchType,
		[]byte(`{"spec":{"replicas":3}}`), metav1.PatchOptions{}, "scale"); !apierrors.IsForbidden(err) {
		t.Fatal("writer could scale a managed Deployment")
	}
	if _, err := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{}`), metav1.PatchOptions{}, "status"); !apierrors.IsForbidden(err) {
		t.Fatal("writer could patch status")
	}
	repeated = scaleApplication(t, objects, app, 1)
	if repeated.GetGeneration() != app.GetGeneration() {
		t.Fatal("repeated start changed the Application")
	}
	if d := currentDeployment(t, admin, app); d.UID != initial.UID || d.Generation != initial.Generation {
		t.Fatal("repeated start changed the Deployment")
	}

	// Complete both a healthy stop and a stop during an interrupted pull.
	// Each explicit start must reuse the identity and recover the same route.
	stopAndResume := func() {
		t.Helper()
		before := currentDeployment(t, admin, app)
		observeExit := watchDrain(t, admin, app, old)
		app = scaleApplication(t, objects, app, 0)
		waitLifecycle(t, objects, app, "False", "True")
		verifyDrain(t, admin, app, service)
		observeExit(nil)
		held := currentDeployment(t, admin, app)
		if held.UID != before.UID || !equality.Semantic.DeepEqual(held.Spec.Template, before.Spec.Template) {
			t.Fatal("stop changed the Deployment or its template")
		}
		if held.Spec.Template.Spec.Containers[0].Image != "paas-engine/drain-fixture:v1" {
			app = patchConfiguration(t, objects, app, `{"spec":{"image":"paas-engine/drain-fixture:v1"}}`)
			waitLifecycle(t, objects, app, "False", "True")
			verifyDrain(t, admin, app, service)
		}
		app = scaleApplication(t, objects, app, 1)
		resumed := verifyRunning(t, admin, objects, app, 1)
		if resumed.UID != initial.UID {
			t.Fatal("resumption changed the Deployment identity")
		}
		sameAllocation(t, service, waitService(t, admin, app, 80))
		waitEndpoints(t, admin, app, service, 80)
		next := readyDeploymentPod(t, admin, resumed)
		if next.UID == old.UID {
			t.Fatal("start reused a terminated Pod")
		}
		old = next
	}
	stopAndResume()
	t.Log("healthy stop and resumption verified")

	// Fail a new revision while the prior Pod still serves. Complete the
	// first stop, then supersede the second stop during graceful termination.
	const badImage = "nginx@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	failPull := func() {
		t.Helper()
		app = patchConfiguration(t, objects, app, `{"spec":{"image":"`+badImage+`"}}`)
		waitLifecycle(t, objects, app, "False", "False")
		err = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(context.Context) (bool, error) {
			for _, pod := range rolloutPods(t, admin, app).Items {
				if pod.Spec.Containers[0].Image != badImage || len(pod.Status.ContainerStatuses) != 1 {
					continue
				}
				waiting := pod.Status.ContainerStatuses[0].State.Waiting
				if waiting != nil && (waiting.Reason == "ErrImagePull" || waiting.Reason == "ImagePullBackOff") {
					t.Logf("failing target pod=%s reason=%s", pod.UID, waiting.Reason)
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			t.Fatal("missing pull failure", err)
		}
		waitLifecycle(t, objects, app, "False", "False", "ImagePullFailed")
		if d := currentDeployment(t, admin, app); d.UID != initial.UID || d.Status.AvailableReplicas != 1 || d.Spec.Template.Spec.Containers[0].Image != badImage {
			t.Fatal("failed rollout lost capacity or rolled back")
		}
	}
	failPull()
	stopAndResume()
	t.Log("complete drain of the pull-failing rollout verified")
	failPull()
	observeResume := watchDrain(t, admin, app, old)
	app = scaleApplication(t, objects, app, 0)
	err = wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, time.Minute, true, func(ctx context.Context) (bool, error) {
		p, err := pods.Get(ctx, old.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		return p.UID == old.UID && p.DeletionTimestamp != nil && p.Spec.TerminationGracePeriodSeconds != nil && *p.Spec.TerminationGracePeriodSeconds == 30, nil
	})
	if err != nil {
		t.Fatal("expected graceful termination of the prior target", err)
	}
	t.Logf("terminating pod=%s gracePeriod=%ds Application generation=%d", old.UID, *old.Spec.TerminationGracePeriodSeconds, app.GetGeneration())
	app = patchConfiguration(t, objects, app, `{"spec":{"image":"`+fixtureNginx+`","probe":{"readiness":{"path":"/"}},"resources":{"requests":{"cpu":"125m","memory":"80Mi"},"limits":{"cpu":"300m","memory":"160Mi"}}}}`)
	observeTemplate := watchResumeTemplate(t, admin, app)
	app = scaleApplication(t, objects, app, 2)
	terminating, err := pods.Get(ctx, old.Name, metav1.GetOptions{})
	if err != nil || terminating.UID != old.UID || terminating.DeletionTimestamp == nil {
		t.Fatal("start did not overlap termination", err)
	}
	if d := currentDeployment(t, admin, app); *d.Spec.Replicas != 0 || d.Spec.Template.Spec.Containers[0].Image != badImage {
		t.Fatal("capacity or template changed before drain completed")
	}
	waitLifecycle(t, objects, app, "False", "False")
	restartManager(t, admin)
	resumed := verifyRunning(t, admin, objects, app, 2)
	observeResume(resumed)
	observeTemplate(resumed)
	if resumed.UID != initial.UID {
		t.Fatal("start replaced the Deployment")
	}
	sameAllocation(t, service, waitService(t, admin, app, 80))
	waitEndpoints(t, admin, app, service, 80)
	t.Log("start during drain recovered the latest image, requests, limits and count after manager restart")

	app = patchConfiguration(t, objects, app, `{"spec":{"probe":{"readiness":{"path":"/does-not-exist"}}}}`)
	waitLifecycle(t, objects, app, "False", "False")
	err = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		for _, pod := range rolloutPods(t, admin, app).Items {
			if pod.Spec.Containers[0].ReadinessProbe == nil || podReadyCondition(&pod) {
				continue
			}
			events, err := admin.CoreV1().Events(app.GetNamespace()).List(ctx, metav1.ListOptions{FieldSelector: "involvedObject.uid=" + string(pod.UID)})
			if err != nil {
				return false, err
			}
			for _, event := range events.Items {
				if event.Reason == "Unhealthy" {
					t.Logf("unhealthy target pod=%s", pod.UID)
					return true, nil
				}
			}
		}
		return false, nil
	})
	if err != nil {
		t.Fatal("missing unhealthy target", err)
	}
	app = scaleApplication(t, objects, app, 0)
	// Restart while stop is outstanding. The replacement manager must
	// reconstruct the request even if Kubernetes has already begun draining.
	restartManager(t, admin)
	waitLifecycle(t, objects, app, "False", "True")
	verifyDrain(t, admin, app, service)
	app, err = objects.Patch(ctx, app.GetName(), types.JSONPatchType,
		[]byte(`[{"op":"remove","path":"/spec/probe"}]`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal("remove failed probe while stopped", err)
	}
	waitLifecycle(t, objects, app, "False", "True")
	verifyDrain(t, admin, app, service)

	// External drift is an administrator fixture action. A writer must never
	// have this access, and the Operator must repair it while stopped.
	deployments := admin.AppsV1().Deployments(app.GetNamespace())
	held := currentDeployment(t, admin, app)
	drift, err := deployments.Patch(ctx, held.Name, types.JSONPatchType,
		[]byte(fmt.Sprintf(`[{"op":"test","path":"/metadata/uid","value":%q},{"op":"test","path":"/metadata/resourceVersion","value":%q},{"op":"replace","path":"/spec/replicas","value":1}]`, held.UID, held.ResourceVersion)), metav1.PatchOptions{})
	if err != nil {
		t.Fatal("inject stopped scale drift", err)
	}
	err = wait.PollUntilContextTimeout(ctx, 250*time.Millisecond, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, err := deployments.Get(ctx, held.Name, metav1.GetOptions{})
		if err != nil || d.UID != held.UID || d.Generation <= drift.Generation || d.Status.ObservedGeneration != d.Generation || *d.Spec.Replicas != 0 || d.Status.Replicas != 0 {
			return false, err
		}
		// A previously confirmed Stopped condition may still be visible.
		// Recheck actual descendants after the corrected child generation.
		sets, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(held.Spec.Selector)})
		if err != nil {
			return false, err
		}
		for _, rs := range sets.Items {
			if rs.Spec.Replicas == nil || *rs.Spec.Replicas != 0 || rs.Status.Replicas != 0 || rs.Status.ObservedGeneration != rs.Generation {
				return false, nil
			}
		}
		return len(rolloutPods(t, admin, app).Items) == 0, nil
	})
	if err != nil {
		t.Fatal("stop did not correct external scale-up", err)
	}
	waitLifecycle(t, objects, app, "False", "True")
	verifyDrain(t, admin, app, service)
	checkSupersession(t, admin, writer, objects, app, service)
	t.Log("selected=1 executed=1 native stop, start, recovery and UID replacement verified")
}

func watchResumeTemplate(t *testing.T, admin *kubernetes.Clientset, app *unstructured.Unstructured) func(*appsv1.Deployment) {
	t.Helper()
	held := currentDeployment(t, admin, app)
	stream, err := admin.AppsV1().Deployments(app.GetNamespace()).Watch(t.Context(), metav1.ListOptions{
		FieldSelector: "metadata.name=" + held.Name, ResourceVersion: held.ResourceVersion,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stream.Stop)
	return func(resumed *appsv1.Deployment) {
		t.Helper()
		defer stream.Stop()
		timer := time.NewTimer(45 * time.Second)
		defer timer.Stop()
		var observedZero bool
		for {
			select {
			case <-timer.C:
				t.Fatal("missing Deployment transition evidence")
			case event, ok := <-stream.ResultChan():
				d, valid := event.Object.(*appsv1.Deployment)
				if !ok || !valid || event.Type != watch.Modified || d.UID != held.UID || d.Spec.Replicas == nil {
					t.Fatal("unexpected Deployment event during restart")
				}
				matches := equality.Semantic.DeepEqual(d.Spec.Template, resumed.Spec.Template)
				if *d.Spec.Replicas == 0 {
					if matches && d.Status.ObservedGeneration == d.Generation && d.Status.Replicas == 0 {
						observedZero = true
					}
					continue
				}
				if !observedZero || !matches || *d.Spec.Replicas != *resumed.Spec.Replicas {
					t.Fatal("positive scale preceded observation of the latest template at zero")
				}
				t.Logf("observed latest template at zero before restoring %d replicas", *d.Spec.Replicas)
				return
			}
		}
	}
}

func checkSupersession(t *testing.T, admin *kubernetes.Clientset, writer dynamic.Interface, objects dynamic.ResourceInterface, app *unstructured.Unstructured, service *corev1.Service) {
	t.Helper()
	ctx := t.Context()
	app = patchConfiguration(t, objects, app, `{"spec":{"image":"paas-engine/drain-fixture:v1"}}`)
	app = scaleApplication(t, objects, app, 1)
	running := verifyRunning(t, admin, objects, app, 1)
	old := readyDeploymentPod(t, admin, running)
	observeExit := watchDrain(t, admin, app, old)
	app = scaleApplication(t, objects, app, 0)
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, time.Minute, true, func(ctx context.Context) (bool, error) {
		d, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, running.Name, metav1.GetOptions{})
		if err != nil || d.UID != running.UID || d.Spec.Replicas == nil || *d.Spec.Replicas != 0 {
			return false, err
		}
		p, err := admin.CoreV1().Pods(app.GetNamespace()).Get(ctx, old.Name, metav1.GetOptions{})
		return err == nil && p.UID == old.UID && p.DeletionTimestamp != nil, err
	}); err != nil {
		t.Fatal("stop did not reach terminating Pod", err)
	}
	app = scaleApplication(t, objects, app, 1)
	app = scaleApplication(t, objects, app, 0)
	waitLifecycle(t, objects, app, "False", "True")
	verifyDrain(t, admin, app, service)
	observeExit(nil)
	t.Log("superseding zero prevented activation during drain")
	app = scaleApplication(t, objects, app, 2)
	verifyRunning(t, admin, objects, app, 2)
	app = scaleApplication(t, objects, app, 3)
	verifyRunning(t, admin, objects, app, 3)
	sameAllocation(t, service, waitService(t, admin, app, 80))
	uid := app.GetUID()
	sets, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(running.Spec.Selector)})
	if err != nil || len(sets.Items) == 0 {
		t.Fatal("missing owned ReplicaSets before deletion", err)
	}
	if err := objects.Delete(ctx, app.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal("delete original Application", err)
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 90*time.Second, true, func(ctx context.Context) (bool, error) {
		_, appErr := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		_, deploymentErr := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, running.Name, metav1.GetOptions{})
		_, serviceErr := admin.CoreV1().Services(app.GetNamespace()).Get(ctx, service.Name, metav1.GetOptions{})
		remaining, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(running.Spec.Selector)})
		return apierrors.IsNotFound(appErr) && apierrors.IsNotFound(deploymentErr) && apierrors.IsNotFound(serviceErr) &&
			len(rolloutPods(t, admin, app).Items) == 0 && len(remaining.Items) == 0, err
	})
	if err != nil {
		t.Fatal("owned resources did not disappear", err)
	}
	next := createApplicationIn(t, writer, app.GetName(), app.GetNamespace(), map[string]any{"replicas": int64(0)})
	if next.GetUID() == uid {
		t.Fatal("replacement reused the former UID")
	}
	if err := objects.Delete(ctx, next.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); !apierrors.IsConflict(err) {
		t.Fatal("stale deletion was not rejected", err)
	}
	if _, err := fixtureUser(t, "scaler").Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, next.GetName(), types.JSONPatchType,
		[]byte(fmt.Sprintf(`[{"op":"test","path":"/metadata/uid","value":%q},{"op":"add","path":"/spec/replicas","value":1}]`, uid)), metav1.PatchOptions{}, "scale"); err == nil {
		t.Fatal("stale UID scaled a new instance")
	}
	waitLifecycle(t, objects, next, "False", "True")
	verifyAbsent(t, admin, next)
	t.Logf("replacement application=%s previous application=%s", next.GetUID(), uid)
}
