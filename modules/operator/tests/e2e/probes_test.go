//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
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
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func TestSimpleProbes(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	app := createApplication(t, provision, "simple-probes")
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
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	apply := func(patch string) *unstructured.Unstructured {
		t.Helper()
		v, e := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	app = apply(`{"spec":{"image":"paas-engine/probe-fixture:v1","port":80,"probe":{"startup":{"path":"/startup"},"readiness":{"path":"/ready"}}}}`)
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	control := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": api.ControlName(app.GetUID()), "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": app.GetName(), "namespace": app.GetNamespace(), "uid": string(app.GetUID())}, "intent": "running"}}}
	control, err = provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	ds := admin.AppsV1().Deployments(app.GetNamespace())
	var selector string
	poll := func(timeout time.Duration, f func(context.Context) (bool, error)) {
		t.Helper()
		if err := wait.PollUntilContextTimeout(ctx, time.Second, timeout, true, f); err != nil {
			t.Fatal(err)
		}
	}
	owned := func(d *appsv1.Deployment, p *corev1.Pod) bool {
		t.Helper()
		owner := metav1.GetControllerOf(d)
		if owner == nil || owner.UID != app.GetUID() || owner.Kind != "Application" {
			t.Fatal("wrong Deployment owner")
		}
		ref := metav1.GetControllerOf(p)
		if ref == nil || ref.Kind != "ReplicaSet" {
			return false
		}
		rs, err := admin.AppsV1().ReplicaSets(p.Namespace).Get(ctx, ref.Name, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("cannot verify ReplicaSet ownership: %v", err)
		}
		if rs.UID != ref.UID {
			t.Fatal("ReplicaSet identity changed")
		}
		parent := metav1.GetControllerOf(rs)
		return parent != nil && parent.Kind == "Deployment" && parent.UID == d.UID
	}
	observed := func(p *corev1.Pod, reason, message string) bool {
		t.Helper()
		events, err := admin.CoreV1().Events(p.Namespace).List(ctx, metav1.ListOptions{FieldSelector: "involvedObject.uid=" + string(p.UID)})
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events.Items {
			if ev.InvolvedObject.UID == p.UID && ev.Reason == reason && strings.Contains(strings.ToLower(ev.Message), message) {
				return true
			}
		}
		return false
	}
	noFalseReady := func(currentApp, currentControl *unstructured.Unstructured) {
		t.Helper()
		live, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		observedGeneration, hasGeneration, _ := unstructured.NestedInt64(live.Object, "status", "observedGeneration")
		controlUID, hasControlUID, _ := unstructured.NestedString(live.Object, "status", "observedControl", "uid")
		controlGeneration, hasControlGeneration, _ := unstructured.NestedInt64(live.Object, "status", "observedControl", "generation")
		if !hasGeneration || observedGeneration != currentApp.GetGeneration() || !hasControlUID || controlUID != string(currentControl.GetUID()) || !hasControlGeneration || controlGeneration != currentControl.GetGeneration() {
			return
		}
		conditions, _, err := unstructured.NestedSlice(live.Object, "status", "conditions")
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range conditions {
			c, ok := v.(map[string]any)
			conditionGeneration, generationOK := c["observedGeneration"].(int64)
			if ok && generationOK && c["type"] == "Ready" && c["status"] == "True" && conditionGeneration == currentApp.GetGeneration() {
				t.Fatal("false Ready during failure or drain")
			}
		}
	}
	start := time.Now()
	var sawStartup bool
	var readyAt time.Time
	var initialPod types.UID
	var sawReadinessFailure, sawUnavailable bool
	var observedAvailable time.Time
	poll(5*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		selector = metav1.FormatLabelSelector(d.Spec.Selector)
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		for _, p := range pods.Items {
			if len(p.Status.ContainerStatuses) == 0 || !owned(d, &p) || p.Spec.Containers[0].Image != "paas-engine/probe-fixture:v1" {
				continue
			}
			c := p.Spec.Containers[0]
			if c.StartupProbe == nil || c.StartupProbe.HTTPGet == nil || c.StartupProbe.HTTPGet.Path != "/startup" || c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != "/ready" || c.LivenessProbe != nil {
				t.Fatal("unexpected admitted probes")
			}
			s := p.Status.ContainerStatuses[0]
			if s.Started != nil && !*s.Started && !s.Ready && observed(&p, "Unhealthy", "startup probe failed") {
				sawStartup = true
				initialPod = p.UID
			}
			if p.UID == initialPod && s.Started != nil && *s.Started && !s.Ready && observed(&p, "Unhealthy", "readiness probe failed") {
				sawReadinessFailure = true
			}
			if p.UID == initialPod && s.Ready && s.Started != nil && *s.Started {
				for _, c := range p.Status.Conditions {
					if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
						if !readyAt.Equal(c.LastTransitionTime.Time) {
							sawUnavailable = false
							readyAt = c.LastTransitionTime.Time
						}
						if d.Status.AvailableReplicas == 0 {
							sawUnavailable = true
						}
					}
				}
			} else {
				readyAt = time.Time{}
			}
			if s.RestartCount != 0 {
				return false, nil
			}
		}
		if !sawStartup || readyAt.IsZero() || d.Status.ObservedGeneration < d.Generation || d.Status.AvailableReplicas != 1 {
			return false, nil
		}
		observedAvailable = time.Now()
		if !sawReadinessFailure || !sawUnavailable || d.Status.ReadyReplicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.Replicas != 1 {
			t.Fatal("missing startup/readiness or availability transition")
		}
		for _, pod := range pods.Items {
			if pod.UID != initialPod {
				continue
			}
			log, err := admin.CoreV1().Pods(pod.Namespace).GetLogs(pod.Name, &corev1.PodLogOptions{TailLines: ptr(int64(80))}).DoRaw(ctx)
			if err != nil {
				return false, err
			}
			// The disposable image records only the URI and response code.
			// Match a complete sequence and never print unfiltered logs.
			var startupOK, readinessFailed, readinessOK bool
			for _, line := range strings.Split(string(log), "\n") {
				switch strings.TrimSpace(line) {
				case "probe /startup 200":
					startupOK = true
				case "probe /ready 404":
					if !startupOK {
						t.Fatal("readiness ran before successful startup")
					}
					readinessFailed = true
				case "probe /ready 200":
					if !readinessFailed {
						t.Fatal("readiness success was not preceded by a failed request")
					}
					readinessOK = true
				}
			}
			if !startupOK || !readinessFailed || !readinessOK {
				t.Fatalf("ordered requests missing: startup=%t readiness failure=%t readiness success=%t", startupOK, readinessFailed, readinessOK)
			}
			t.Logf("first readiness request followed successful startup, readiness 404 then 200, image=%s ReplicaSet=%s", pod.Status.ContainerStatuses[0].ImageID, metav1.GetControllerOf(&pod).UID)
		}
		return true, nil
	})
	d, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range d.Status.Conditions {
		t.Logf("Deployment generation=%d observed=%d type=%s status=%s reason=%s", d.Generation, d.Status.ObservedGeneration, c.Type, c.Status, c.Reason)
	}
	if d.Spec.MinReadySeconds != 10 || d.Spec.Template.Spec.Containers[0].LivenessProbe != nil || observedAvailable.Sub(readyAt) < 10*time.Second {
		t.Fatal("availability interval or liveness unexpected")
	}
	t.Logf("startup failure then PodReady=True for Pod=%s", initialPod)
	t.Logf("delayed startup observed; ready after %s, available after %s; Application generation=%d control UID=%s generation=%d Deployment generation=%d", readyAt.Sub(start), observedAvailable.Sub(start), app.GetGeneration(), control.GetUID(), control.GetGeneration(), d.Generation)
	original := d.DeepCopy()
	sameInput := apply(`{"spec":{"probe":{"startup":{"path":"/startup"},"readiness":{"path":"/ready"}}}}`)
	if sameInput.GetGeneration() != app.GetGeneration() {
		t.Fatal("identical probe changed the Application generation")
	}
	changed := apply(`{"spec":{"resources":{"requests":{"cpu":"0.1"}}}}`)
	reconciliationObserver(t, admin)(changed, "deployment unchanged")
	same, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil || same.ResourceVersion != original.ResourceVersion || !reflect.DeepEqual(same.Spec.Template, original.Spec.Template) {
		t.Fatal("equivalent update changed template")
	}
	for _, patch := range []string{`{"spec":{"port":null}}`, `{"spec":{"probe":{"startup":{"exec":{"command":["true"]}}}}}`, `{"spec":{"probe":{"readiness":{"periodSeconds":1}}}}`} {
		if _, err = objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{}); !apierrors.IsInvalid(err) {
			t.Fatalf("expected invalid probe input, got %v", err)
		}
	}
	after, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
	if err != nil || after.GetGeneration() != changed.GetGeneration() || !reflect.DeepEqual(after.Object["spec"], changed.Object["spec"]) {
		t.Fatal("invalid update persisted")
	}
	unchanged, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil || !reflect.DeepEqual(unchanged.Spec.Template, same.Spec.Template) {
		t.Fatal("invalid update changed workload")
	}
	failing := apply(`{"spec":{"probe":{"readiness":{"path":"/missing"}}}}`)
	var failedPod types.UID
	poll(5*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		noFalseReady(failing, control)
		readiness := d.Spec.Template.Spec.Containers[0].ReadinessProbe
		if d.UID != original.UID || d.Generation <= original.Generation || d.Status.ObservedGeneration < d.Generation || readiness == nil || readiness.HTTPGet == nil || readiness.HTTPGet.Path != "/missing" {
			return false, nil
		}
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		for _, p := range pods.Items {
			if p.DeletionTimestamp == nil && owned(d, &p) && p.Spec.Containers[0].ReadinessProbe != nil && p.Spec.Containers[0].ReadinessProbe.HTTPGet.Path == "/missing" && len(p.Status.ContainerStatuses) > 0 {
				s := p.Status.ContainerStatuses[0]
				if observed(&p, "Unhealthy", "readiness probe failed") && s.Started != nil && *s.Started && !s.Ready && s.RestartCount == 0 && d.Status.AvailableReplicas == 1 && d.Status.ReadyReplicas == 1 && d.Status.UpdatedReplicas == 1 {
					failedPod = p.UID
					return true, nil
				}
			}
		}
		return false, nil
	})
	failedSince := time.Now()
	poll(time.Minute, func(ctx context.Context) (bool, error) {
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		noFalseReady(failing, control)
		current, err := ds.Get(ctx, name, metav1.GetOptions{})
		if err != nil || current.UID != original.UID || current.Status.AvailableReplicas != 1 || current.Status.ReadyReplicas != 1 {
			return false, fmt.Errorf("old capacity disappeared during failed readiness")
		}
		oldReady := false
		for _, p := range pods.Items {
			if p.UID == initialPod && p.DeletionTimestamp == nil && owned(current, &p) && len(p.Status.ContainerStatuses) == 1 && p.Status.ContainerStatuses[0].Ready {
				oldReady = true
			}
		}
		if !oldReady {
			return false, fmt.Errorf("original Pod no longer serving")
		}
		for _, p := range pods.Items {
			if p.UID == failedPod && p.DeletionTimestamp == nil && len(p.Status.ContainerStatuses) > 0 {
				status := p.Status.ContainerStatuses[0]
				if status.RestartCount != 0 || status.Ready {
					t.Fatal("failing readiness restarted or became ready")
				}
				return time.Since(failedSince) >= 20*time.Second, nil
			}
		}
		return false, nil
	})
	t.Logf("readiness failed without restart with old capacity retained; Application generation=%d Pod=%s", failing.GetGeneration(), failedPod)
	recovered := apply(`{"spec":{"probe":{"readiness":{"path":"/index.html"}}}}`)
	poll(5*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		readiness := d.Spec.Template.Spec.Containers[0].ReadinessProbe
		if d.UID != original.UID || readiness == nil || readiness.HTTPGet == nil || readiness.HTTPGet.Path != "/index.html" || d.Status.ObservedGeneration < d.Generation || d.Status.AvailableReplicas != 1 || d.Status.ReadyReplicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.Replicas != 1 {
			return false, nil
		}
		pods, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if err != nil {
			return false, err
		}
		for _, p := range pods.Items {
			if p.UID == initialPod || p.UID == failedPod || p.DeletionTimestamp != nil || !owned(d, &p) || len(p.Status.ContainerStatuses) != 1 || !p.Status.ContainerStatuses[0].Ready {
				continue
			}
			probe := p.Spec.Containers[0].ReadinessProbe
			if probe != nil && probe.HTTPGet != nil && probe.HTTPGet.Path == "/index.html" {
				t.Logf("recovered Pod=%s runtimeImage=%s Deployment generation=%d", p.UID, p.Status.ContainerStatuses[0].ImageID, d.Generation)
				return true, nil
			}
		}
		return false, nil
	})
	t.Logf("readiness recovered Application generation=%d", recovered.GetGeneration())
	removed := apply(`{"spec":{"probe":{"readiness":null}}}`)
	poll(3*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		c := d.Spec.Template.Spec.Containers[0]
		return c.ReadinessProbe == nil && c.StartupProbe != nil && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1, nil
	})
	t.Logf("readiness probe removal observed Application generation=%d", removed.GetGeneration())
	// The failure threshold is intentionally the reviewed 60*5s budget.
	failed := apply(`{"spec":{"probe":{"startup":{"path":"/missing"},"readiness":{"path":"/"}}}}`)
	poll(8*time.Minute, func(ctx context.Context) (bool, error) {
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		noFalseReady(failed, control)
		d, err := ds.Get(ctx, name, metav1.GetOptions{})
		if err != nil || d.UID != original.UID || d.Status.ObservedGeneration < d.Generation {
			return false, nil
		}
		for _, p := range pods.Items {
			if p.DeletionTimestamp == nil && owned(d, &p) && p.Spec.Containers[0].StartupProbe != nil && p.Spec.Containers[0].StartupProbe.HTTPGet.Path == "/missing" && len(p.Status.ContainerStatuses) > 0 && p.Status.ContainerStatuses[0].RestartCount > 0 && observed(&p, "Unhealthy", "startup probe failed") && observed(&p, "Killing", "failed startup probe") {
				t.Logf("startup failure restarted Pod=%s count=%d", p.UID, p.Status.ContainerStatuses[0].RestartCount)
				return true, nil
			}
		}
		return false, nil
	})
	t.Logf("startup failure Application generation=%d control generation=%d", failed.GetGeneration(), control.GetGeneration())
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "fixture-probes-manager"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, ResourceNames: []string{control.GetName()}, Verbs: []string{"get", "patch"}}}}
	if _, err = admin.RbacV1().Roles(systemNS).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: role.Name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "Group", APIGroup: rbacv1.GroupName, Name: "paas-engine:management"}}}
	if _, err = admin.RbacV1().RoleBindings(systemNS).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	manager, err := dynamic.NewForConfig(actorConfig(t, cfg, "management"))
	if err != nil {
		t.Fatal(err)
	}
	managed := manager.Resource(controls).Namespace(systemNS)
	var current *unstructured.Unstructured
	poll(15*time.Second, func(ctx context.Context) (bool, error) {
		var e error
		current, e = managed.Get(ctx, control.GetName(), metav1.GetOptions{})
		return e == nil, nil
	})
	if current.GetUID() != control.GetUID() {
		t.Fatal("control identity changed")
	}
	patch, err := json.Marshal([]map[string]any{{"op": "test", "path": "/metadata/uid", "value": current.GetUID()}, {"op": "test", "path": "/metadata/resourceVersion", "value": current.GetResourceVersion()}, {"op": "test", "path": "/spec/applicationRef", "value": current.Object["spec"].(map[string]any)["applicationRef"]}, {"op": "replace", "path": "/spec/intent", "value": "stopped"}})
	if err != nil {
		t.Fatal(err)
	}
	beforeStop, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil || beforeStop.UID != original.UID || beforeStop.Spec.Template.Spec.TerminationGracePeriodSeconds == nil || *beforeStop.Spec.Template.Spec.TerminationGracePeriodSeconds != 30 {
		t.Fatal("invalid drain target or grace period")
	}
	noFalseReady(failed, current)
	// Track both live revisions and their current container instances. Read
	// the entire namespace so a label change cannot hide an owned Pod.
	var pending *corev1.PodList
	var expectedExit map[types.UID]string
	poll(45*time.Second, func(ctx context.Context) (bool, error) {
		var err error
		pending, err = admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, err
		}
		expectedExit = map[types.UID]string{}
		var startupBlocked, retained bool
		for _, pod := range pending.Items {
			if !owned(beforeStop, &pod) {
				if pod.Labels["paas.mhmirzaei.ir/application-uid"] == string(app.GetUID()) {
					return false, fmt.Errorf("cannot verify selected Pod owner")
				}
				continue
			}
			if pod.DeletionTimestamp != nil || len(pod.Status.ContainerStatuses) != 1 {
				return false, nil
			}
			status := pod.Status.ContainerStatuses[0]
			if status.State.Running == nil || status.ContainerID == "" {
				return false, nil
			}
			expectedExit[pod.UID] = status.ContainerID
			startup := pod.Spec.Containers[0].StartupProbe
			if startup != nil && startup.HTTPGet != nil && startup.HTTPGet.Path == "/missing" && status.RestartCount > 0 && status.Started != nil && !*status.Started && !status.Ready {
				// Current container logs exclude previous instances. Recheck
				// the ID after reading to reject evidence from a later restart.
				data, err := admin.CoreV1().Pods(pod.Namespace).GetLogs(pod.Name, &corev1.PodLogOptions{TailLines: ptr(int64(30))}).DoRaw(ctx)
				if err != nil {
					return false, err
				}
				if !strings.Contains(string(data), "probe /missing 404") {
					return false, nil
				}
				live, err := admin.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
				if err != nil {
					return false, err
				}
				if live.UID != pod.UID || len(live.Status.ContainerStatuses) != 1 || live.Status.ContainerStatuses[0].ContainerID != status.ContainerID || live.Status.ContainerStatuses[0].Ready || live.DeletionTimestamp != nil {
					return false, nil
				}
				startupBlocked = true
			}
			if startup != nil && startup.HTTPGet != nil && startup.HTTPGet.Path == "/startup" && status.Ready {
				retained = true
			}
		}
		return startupBlocked && retained && len(expectedExit) == 2, nil
	})
	t.Log("current restarted container returned startup HTTP 404 before stop")
	// A clean exit and fixture marker distinguish a graceful nginx shutdown
	// from a Pod disappearing after a forced kill.
	stream, err := admin.CoreV1().Pods(app.GetNamespace()).Watch(ctx, metav1.ListOptions{ResourceVersion: pending.ResourceVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Stop()
	stopped, err := managed.Patch(ctx, control.GetName(), types.JSONPatchType, patch, metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	exits := 0
	for exits < len(expectedExit) {
		select {
		case <-timer.C:
			t.Fatal("missing graceful termination evidence")
		case event, ok := <-stream.ResultChan():
			if !ok || event.Type == watch.Error {
				t.Fatal("Pod watch ended during drain")
			}
			pod, ok := event.Object.(*corev1.Pod)
			if !ok || pod.DeletionTimestamp == nil || len(pod.Status.ContainerStatuses) != 1 {
				continue
			}
			containerID, tracked := expectedExit[pod.UID]
			if !tracked || containerID == "" {
				continue
			}
			term := pod.Status.ContainerStatuses[0].State.Terminated
			if term == nil {
				continue
			}
			if term.ContainerID != containerID || term.ExitCode != 0 || term.Message != "nginx exited gracefully" {
				t.Fatal("missing fixture shutdown marker or unsuccessful exit")
			}
			expectedExit[pod.UID] = ""
			exits++
			t.Logf("graceful exit Pod=%s code=%d", pod.UID, term.ExitCode)
		}
	}
	poll(3*time.Minute, func(ctx context.Context) (bool, error) {
		noFalseReady(failed, stopped)
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		if d.UID != beforeStop.UID || !reflect.DeepEqual(d.Spec.Template, beforeStop.Spec.Template) {
			t.Fatal("stop changed Deployment or template identity")
		}
		if d.Spec.Replicas == nil || *d.Spec.Replicas != 0 || d.Status.ObservedGeneration < d.Generation || d.Status.Replicas != 0 {
			return false, nil
		}
		sets, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, err
		}
		ownedSets := map[types.UID]bool{}
		for _, rs := range sets.Items {
			ref := metav1.GetControllerOf(&rs)
			if ref == nil || ref.Kind != "Deployment" || ref.UID != d.UID {
				continue
			}
			ownedSets[rs.UID] = true
			if rs.Spec.Replicas == nil || *rs.Spec.Replicas != 0 || rs.Status.Replicas != 0 || rs.Status.ObservedGeneration < rs.Generation {
				return false, nil
			}
		}
		pods, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, err
		}
		for _, pod := range pods.Items {
			ref := metav1.GetControllerOf(&pod)
			if ref != nil && ownedSets[ref.UID] || pod.Labels["paas.mhmirzaei.ir/application-uid"] == string(app.GetUID()) {
				return false, nil
			}
		}
		return len(ownedSets) > 0, nil
	})
	stored, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	current, err = managed.Get(ctx, control.GetName(), metav1.GetOptions{})
	if err != nil || current.GetUID() != stopped.GetUID() || current.GetGeneration() != stopped.GetGeneration() || stored.GetUID() != failed.GetUID() || stored.GetGeneration() != failed.GetGeneration() {
		t.Fatal("Application or control changed during drain")
	}
	waitReadyObservation(t, objects, failed, stopped, "False")
	noFalseReady(failed, stopped)
	t.Logf("drained startup-failing workload Application generation=%d control UID=%s generation=%d", failed.GetGeneration(), stopped.GetUID(), stopped.GetGeneration())
}
