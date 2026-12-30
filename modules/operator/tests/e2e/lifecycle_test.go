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
	"k8s.io/client-go/tools/clientcmd"
)

func waitLifecycle(t *testing.T, objects dynamic.ResourceInterface, app, control *unstructured.Unstructured, ready, stopped string, reason ...string) api.ApplicationStatus {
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
		if control == nil {
			if status.ObservedControl != nil {
				return false, nil
			}
		} else if status.ObservedControl == nil || status.ObservedControl.UID != control.GetUID() || status.ObservedControl.Generation != control.GetGeneration() {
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
	t.Logf("application=%s generation=%d observedControl=%v Ready=%s reason=%s Stopped=%s transition=%s", app.GetUID(), app.GetGeneration(),
		observed.Status.ObservedControl, ready, meta.FindStatusCondition(observed.Status.Conditions, "Ready").Reason, stopped, meta.FindStatusCondition(observed.Status.Conditions, "Stopped").LastTransitionTime)
	return observed.Status
}

func requestIntent(t *testing.T, objects, management dynamic.ResourceInterface, app, control *unstructured.Unstructured, intent string) *unstructured.Unstructured {
	t.Helper()
	next, err := patchIntent(t.Context(), objects, management, app, control, intent)
	if err != nil {
		t.Fatal("conditional management command failed", err)
	}
	t.Logf("committed intent=%s control=%s generation=%d", intent, next.GetUID(), next.GetGeneration())
	return next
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

func verifyRunning(t *testing.T, admin *kubernetes.Clientset, objects dynamic.ResourceInterface, app, control *unstructured.Unstructured, count int32) *appsv1.Deployment {
	t.Helper()
	waitLifecycle(t, objects, app, control, "True", "False")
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
	admin, writer, app, control := serviceFixture(t, "replica-scaling", 80, fixtureNginx)
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	first := verifyRunning(t, admin, objects, app, control, 1)
	if _, found, _ := unstructured.NestedFieldNoCopy(app.Object, "spec", "replicas"); found {
		t.Fatal("default replica test unexpectedly supplied a count")
	}
	service := waitService(t, admin, app, 80)
	rs := metav1.GetControllerOf(readyDeploymentPod(t, admin, first)).UID
	verifyScale := func(count int32) {
		t.Helper()
		d := verifyRunning(t, admin, objects, app, control, count)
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
	app = patchConfiguration(t, objects, app, `{"spec":{"replicas":3}}`)
	verifyScale(3)
	app = patchConfiguration(t, objects, app, `{"spec":{"replicas":1}}`)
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
	app = patchConfiguration(t, objects, app, `{"spec":{"replicas":3}}`)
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
	waitLifecycle(t, objects, app, control, "False", "False", "Unschedulable")
	blocked := currentDeployment(t, admin, app)
	if *blocked.Spec.Replicas != 3 || blocked.Status.AvailableReplicas == 0 {
		t.Fatal("capacity shortage changed intent or removed the previous capacity")
	}
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	verifyScale(3)
	app = patchConfiguration(t, objects, app, `{"spec":{"replicas":1}}`)
	verifyScale(1)
	t.Log("selected=1 executed=1 1→3→1 and recovery from unschedulable scale-up verified")
}

// Inject failures only on the observer read. A management call must not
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

func verifyCommandGuards(t *testing.T, app, control *unstructured.Unstructured, management dynamic.ResourceInterface) {
	t.Helper()
	counter := &patchCounter{ResourceInterface: management}
	wrong := app.DeepCopy()
	wrong.SetUID("different-instance")
	for name, observer := range map[string]observerResponse{
		"failed":     {err: errors.New("unavailable")},
		"empty":      {},
		"ambiguous":  {result: &unstructured.Unstructured{Object: map[string]any{"kind": "ApplicationList", "items": []any{app.Object, wrong.Object}}}},
		"mismatched": {result: wrong},
	} {
		if _, err := patchIntent(t.Context(), observer, counter, app, control, "running"); err == nil || counter.calls != 0 {
			t.Fatal("management request after invalid Application read", name)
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
	if _, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(t.Context(), name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("unexpected Deployment before running intent", err)
	}
	if len(rolloutPods(t, admin, app).Items) != 0 {
		t.Fatal("unexpected Pods before running intent")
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
					if got.Image != target.Image || !equality.Semantic.DeepEqual(got.Resources, target.Resources) {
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
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	if manager := managerPod(t, admin); len(manager.Spec.Containers) != 1 || manager.Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") {
		t.Fatal("installed operator image does not match fixture")
	}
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
	app := createApplication(t, provision, "protected-lifecycle")
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	app = patchConfiguration(t, objects, app, `{"spec":{"image":"paas-engine/drain-fixture:v1","port":80}}`)
	// Watch from the initial empty list, including the provisioning gap,
	// stopped edits and the first manager replacement.
	pods := admin.CoreV1().Pods(app.GetNamespace())
	opts := metav1.ListOptions{LabelSelector: labels.Set{"paas.mhmirzaei.ir/application-uid": string(app.GetUID())}.String()}
	empty := rolloutPods(t, admin, app)
	if len(empty.Items) != 0 || empty.ResourceVersion == "" {
		t.Fatal("unexpected initial workload")
	}
	opts.ResourceVersion = empty.ResourceVersion
	activity, err := pods.Watch(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer activity.Stop()
	waitLifecycle(t, objects, app, nil, "False", "Unknown")
	verifyAbsent(t, admin, app)
	control := provisionControl(t, provision, app, "stopped")
	management := managementResource(t, admin, app, "fixture-lifecycle-manager")
	verifyCommandGuards(t, app, control, management)
	stopped := waitLifecycle(t, objects, app, control, "False", "True")
	service := waitService(t, admin, app, 80)
	verifyAbsent(t, admin, app)
	restartManager(t, admin)
	app = patchConfiguration(t, objects, app, `{"spec":{"resources":{"requests":{"cpu":"0.1"}}}}`)
	after := waitLifecycle(t, objects, app, control, "False", "True")
	if !meta.FindStatusCondition(stopped.Conditions, "Stopped").LastTransitionTime.Equal(&meta.FindStatusCondition(after.Conditions, "Stopped").LastTransitionTime) {
		t.Fatal("stopped edit changed the transition timestamp")
	}
	// Reapply the same full configuration using only the writer's patch
	// permission. The management intent and both condition times must hold.
	sameSpec, err := json.Marshal(map[string]any{"spec": app.Object["spec"]})
	if err != nil {
		t.Fatal(err)
	}
	reapplied := patchConfiguration(t, objects, app, string(sameSpec))
	if reapplied.GetGeneration() != app.GetGeneration() {
		t.Fatal("identical configuration changed the Application generation")
	}
	if status := waitLifecycle(t, objects, reapplied, control, "False", "True"); !equality.Semantic.DeepEqual(after, status) {
		t.Fatal("identical configuration changed the stopped observation")
	}
	repeated := requestIntent(t, objects, management, app, control, "stopped")
	if repeated.GetResourceVersion() != control.GetResourceVersion() {
		t.Fatal("repeated stop changed the control")
	}
	verifyAbsent(t, admin, app)
	select {
	case event, open := <-activity.ResultChan():
		t.Fatalf("unexpected activity before start: type=%s open=%t", event.Type, open)
	default:
	}
	activity.Stop()
	previous := control
	control = requestIntent(t, objects, management, app, control, "running")
	if _, err := submitIntent(ctx, management, previous, "stopped"); err == nil {
		t.Fatal("stale management command succeeded")
	}
	initial := verifyRunning(t, admin, objects, app, control, 1)
	sameAllocation(t, service, waitService(t, admin, app, 80))
	old := readyDeploymentPod(t, admin, initial)
	writerClient, err := kubernetes.NewForConfig(actorConfig(t, cfg, "configuration-writers"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writerClient.AppsV1().Deployments(app.GetNamespace()).Patch(ctx, initial.Name, types.MergePatchType,
		[]byte(`{"spec":{"replicas":3}}`), metav1.PatchOptions{}, "scale"); !apierrors.IsForbidden(err) {
		t.Fatal("configuration writer could scale a managed Deployment")
	}
	live, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := objects.Update(ctx, live, metav1.UpdateOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("configuration writer could replace an Application")
	}
	if _, err := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{}`), metav1.PatchOptions{}, "status"); !apierrors.IsForbidden(err) {
		t.Fatal("configuration writer could patch status")
	}
	if _, err := writer.Resource(lifecycleControls).Namespace(systemNS).Patch(ctx, control.GetName(), types.MergePatchType,
		[]byte(`{"spec":{"intent":"stopped"}}`), metav1.PatchOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("configuration writer could patch intent")
	}
	repeated = requestIntent(t, objects, management, app, control, "running")
	if repeated.GetResourceVersion() != control.GetResourceVersion() {
		t.Fatal("repeated start changed the control")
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
		control = requestIntent(t, objects, management, app, control, "stopped")
		waitLifecycle(t, objects, app, control, "False", "True")
		verifyDrain(t, admin, app, service)
		observeExit(nil)
		held := currentDeployment(t, admin, app)
		if held.UID != before.UID || !equality.Semantic.DeepEqual(held.Spec.Template, before.Spec.Template) {
			t.Fatal("stop changed the Deployment or its template")
		}
		if held.Spec.Template.Spec.Containers[0].Image != "paas-engine/drain-fixture:v1" {
			app = patchConfiguration(t, objects, app, `{"spec":{"image":"paas-engine/drain-fixture:v1"}}`)
			waitLifecycle(t, objects, app, control, "False", "True")
			verifyDrain(t, admin, app, service)
		}
		control = requestIntent(t, objects, management, app, control, "running")
		resumed := verifyRunning(t, admin, objects, app, control, 1)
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
		waitLifecycle(t, objects, app, control, "False", "False")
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
		waitLifecycle(t, objects, app, control, "False", "False", "ImagePullFailed")
		if d := currentDeployment(t, admin, app); d.UID != initial.UID || d.Status.AvailableReplicas != 1 || d.Spec.Template.Spec.Containers[0].Image != badImage {
			t.Fatal("failed rollout lost capacity or rolled back")
		}
	}
	failPull()
	stopAndResume()
	t.Log("complete drain of the pull-failing rollout verified")
	failPull()
	observeResume := watchDrain(t, admin, app, old)
	control = requestIntent(t, objects, management, app, control, "stopped")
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
	t.Logf("terminating pod=%s gracePeriod=%ds control generation=%d", old.UID, *old.Spec.TerminationGracePeriodSeconds, control.GetGeneration())
	app = patchConfiguration(t, objects, app, `{"spec":{"image":"`+fixtureNginx+`","replicas":2,"resources":{"requests":{"cpu":"125m","memory":"80Mi"},"limits":{"cpu":"300m","memory":"160Mi"}}}}`)
	control = requestIntent(t, objects, management, app, control, "running")
	terminating, err := pods.Get(ctx, old.Name, metav1.GetOptions{})
	if err != nil || terminating.UID != old.UID || terminating.DeletionTimestamp == nil {
		t.Fatal("start did not overlap termination", err)
	}
	if d := currentDeployment(t, admin, app); *d.Spec.Replicas != 0 || d.Spec.Template.Spec.Containers[0].Image != badImage {
		t.Fatal("capacity or template changed before drain completed")
	}
	waitLifecycle(t, objects, app, control, "False", "False")
	restartManager(t, admin)
	resumed := verifyRunning(t, admin, objects, app, control, 2)
	observeResume(resumed)
	if resumed.UID != initial.UID {
		t.Fatal("start replaced the Deployment")
	}
	sameAllocation(t, service, waitService(t, admin, app, 80))
	waitEndpoints(t, admin, app, service, 80)
	t.Log("start during drain recovered the latest image, requests, limits and count after manager restart")

	app = patchConfiguration(t, objects, app, `{"spec":{"probe":{"readiness":{"path":"/does-not-exist"}}}}`)
	waitLifecycle(t, objects, app, control, "False", "False")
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
	control = requestIntent(t, objects, management, app, control, "stopped")
	// Restart while stop is outstanding. The replacement manager must
	// reconstruct the request even if Kubernetes has already begun draining.
	restartManager(t, admin)
	waitLifecycle(t, objects, app, control, "False", "True")
	verifyDrain(t, admin, app, service)
	app, err = objects.Patch(ctx, app.GetName(), types.JSONPatchType,
		[]byte(`[{"op":"remove","path":"/spec/probe"},{"op":"replace","path":"/spec/replicas","value":1}]`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal("remove failed probe and change stopped count", err)
	}
	waitLifecycle(t, objects, app, control, "False", "True")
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
		return err == nil && d.UID == held.UID && d.Generation > drift.Generation && d.Status.ObservedGeneration == d.Generation && *d.Spec.Replicas == 0, err
	})
	if err != nil {
		t.Fatal("stop did not correct external scale-up", err)
	}
	waitLifecycle(t, objects, app, control, "False", "True")
	verifyDrain(t, admin, app, service)
	adminObjects, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	checkControlLoss(t, admin, adminObjects, provision, objects, app, control, service)
	t.Log("selected=1 executed=1 protected stop, start, recovery and UID replacement verified")
}

func checkControlLoss(t *testing.T, admin *kubernetes.Clientset, adminObjects, provision dynamic.Interface, objects dynamic.ResourceInterface, app, control *unstructured.Unstructured, service *corev1.Service) {
	t.Helper()
	ctx := t.Context()
	controls := provision.Resource(lifecycleControls).Namespace(systemNS)
	// Only the explicitly authorized disposable fixture administrator may
	// simulate control loss. The provisioner must choose recovery intent.
	lose := func() {
		t.Helper()
		uid := control.GetUID()
		if err := adminObjects.Resource(lifecycleControls).Namespace(systemNS).Delete(ctx, control.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
			t.Fatal("could not simulate control loss", err)
		}
		waitLifecycle(t, objects, app, nil, "False", "Unknown")
		if _, err := controls.Get(ctx, control.GetName(), metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			t.Fatal("missing control was recreated automatically", err)
		}
	}
	recoverControl := func() {
		t.Helper()
		before := control.GetUID()
		control = provisionControl(t, provision, app, "running")
		if control.GetUID() == before {
			t.Fatal("control recovery reused the previous UID")
		}
	}
	lose()
	app = patchConfiguration(t, objects, app, `{"spec":{"replicas":2}}`)
	waitLifecycle(t, objects, app, nil, "False", "Unknown")
	verifyDrain(t, admin, app, service)
	recoverControl()
	running := verifyRunning(t, admin, objects, app, control, 2)
	lose()
	app = patchConfiguration(t, objects, app, `{"spec":{"replicas":3}}`)
	waitLifecycle(t, objects, app, nil, "False", "Unknown")
	held := currentDeployment(t, admin, app)
	if held.UID != running.UID || *held.Spec.Replicas != 2 || held.Status.AvailableReplicas != 2 ||
		!equality.Semantic.DeepEqual(held.Spec.Template, running.Spec.Template) {
		t.Fatal("missing control changed existing capacity")
	}
	recoverControl()
	verifyRunning(t, admin, objects, app, control, 3)
	sameAllocation(t, service, waitService(t, admin, app, 80))
	// Remove only the recorded Application. Wait for Kubernetes owner
	// cleanup before testing a new instance with the same name.
	uid := app.GetUID()
	if err := provision.Resource(apps).Namespace(app.GetNamespace()).Delete(ctx, app.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal("delete original Application", err)
	}
	err := wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		_, appErr := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		_, deploymentErr := admin.AppsV1().Deployments(app.GetNamespace()).Get(ctx, running.Name, metav1.GetOptions{})
		_, serviceErr := admin.CoreV1().Services(app.GetNamespace()).Get(ctx, service.Name, metav1.GetOptions{})
		return apierrors.IsNotFound(appErr) && apierrors.IsNotFound(deploymentErr) && apierrors.IsNotFound(serviceErr) &&
			len(rolloutPods(t, admin, app).Items) == 0, nil
	})
	if err != nil {
		t.Fatal("owned resources did not disappear", err)
	}
	next := createApplication(t, provision, app.GetName())
	if next.GetUID() == uid || api.ControlName(next.GetUID()) == control.GetName() {
		t.Fatal("replacement reused the former binding")
	}
	waitLifecycle(t, objects, next, nil, "False", "Unknown")
	verifyAbsent(t, admin, next)
	bound := provisionControl(t, provision, next, "stopped")
	waitLifecycle(t, objects, next, bound, "False", "True")
	verifyAbsent(t, admin, next)
	t.Logf("replacement application=%s control=%s previous application=%s control=%s", next.GetUID(), bound.GetUID(), uid, control.GetUID())
}
