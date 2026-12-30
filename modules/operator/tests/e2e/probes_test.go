//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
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
	app = apply(`{"spec":{"image":"paas-engine/probe-fixture:v1","port":80,"probe":{"startup":{"path":"/startup"},"readiness":{"path":"/"}}}}`)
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
	start := time.Now()
	var sawStartup bool
	var readyAt time.Time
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
			if len(p.Status.ContainerStatuses) == 0 {
				continue
			}
			s := p.Status.ContainerStatuses[0]
			if s.Started != nil && !*s.Started && !s.Ready {
				sawStartup = true
			}
			if s.Ready && readyAt.IsZero() {
				readyAt = time.Now()
			}
			if s.RestartCount != 0 {
				return false, nil
			}
		}
		return sawStartup && !readyAt.IsZero() && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == 1, nil
	})
	d, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Spec.MinReadySeconds != 10 || d.Spec.Template.Spec.Containers[0].LivenessProbe != nil || time.Since(readyAt) < 9*time.Second {
		t.Fatal("availability interval or liveness unexpected")
	}
	t.Logf("delayed startup observed; ready after %s, available after %s; Application generation=%d control UID=%s generation=%d Deployment generation=%d", readyAt.Sub(start), time.Since(start), app.GetGeneration(), control.GetUID(), control.GetGeneration(), d.Generation)
	original := d.DeepCopy()
	sameInput := apply(`{"spec":{"probe":{"startup":{"path":"/startup"},"readiness":{"path":"/"}}}}`)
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
		if _, err = objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{}); err == nil {
			t.Fatal("invalid update accepted")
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
		if d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path != "/missing" {
			return false, nil
		}
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		for _, p := range pods.Items {
			if p.DeletionTimestamp == nil && p.Spec.Containers[0].ReadinessProbe != nil && p.Spec.Containers[0].ReadinessProbe.HTTPGet.Path == "/missing" && len(p.Status.ContainerStatuses) > 0 {
				s := p.Status.ContainerStatuses[0]
				if s.Started != nil && *s.Started && !s.Ready && s.RestartCount == 0 && d.Status.AvailableReplicas >= 1 && d.Status.UpdatedReplicas == 1 {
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
	recovered := apply(`{"spec":{"probe":{"readiness":{"path":"/"}}}}`)
	poll(5*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		readiness := d.Spec.Template.Spec.Containers[0].ReadinessProbe
		return readiness != nil && readiness.HTTPGet != nil && readiness.HTTPGet.Path == "/" && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1, nil
	})
	t.Logf("readiness recovered Application generation=%d", recovered.GetGeneration())
	removed := apply(`{"spec":{"probe":{"readiness":null}}}`)
	poll(3*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		c := d.Spec.Template.Spec.Containers[0]
		return c.ReadinessProbe == nil && c.StartupProbe != nil, nil
	})
	t.Logf("readiness probe removal observed Application generation=%d", removed.GetGeneration())
	// The failure threshold is intentionally the reviewed 60*5s budget.
	failed := apply(`{"spec":{"probe":{"startup":{"path":"/missing"},"readiness":{"path":"/"}}}}`)
	poll(8*time.Minute, func(ctx context.Context) (bool, error) {
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		for _, p := range pods.Items {
			if p.DeletionTimestamp == nil && p.Spec.Containers[0].StartupProbe != nil && p.Spec.Containers[0].StartupProbe.HTTPGet.Path == "/missing" && len(p.Status.ContainerStatuses) > 0 && p.Status.ContainerStatuses[0].RestartCount > 0 {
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
	stopped, err := managed.Patch(ctx, control.GetName(), types.JSONPatchType, patch, metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	poll(3*time.Minute, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		pods, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		if d.Spec.Replicas == nil || *d.Spec.Replicas != 0 || d.Status.ObservedGeneration < d.Generation || d.Status.Replicas != 0 || len(pods.Items) != 0 {
			return false, nil
		}
		sets, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if err != nil {
			return false, err
		}
		for _, rs := range sets.Items {
			if rs.Spec.Replicas == nil || *rs.Spec.Replicas != 0 || rs.Status.Replicas != 0 || rs.Status.ObservedGeneration < rs.Generation {
				return false, nil
			}
		}
		return len(sets.Items) > 0, nil
	})
	stored, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	current, err = managed.Get(ctx, control.GetName(), metav1.GetOptions{})
	if err != nil || current.GetUID() != stopped.GetUID() || current.GetGeneration() != stopped.GetGeneration() || stored.GetUID() != failed.GetUID() || stored.GetGeneration() != failed.GetGeneration() {
		t.Fatal("Application or control changed during drain")
	}
	conditions, _, err := unstructured.NestedSlice(stored.Object, "status", "conditions")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range conditions {
		condition, ok := value.(map[string]interface{})
		if ok && condition["type"] == "Ready" && condition["status"] == "True" {
			t.Fatal("drained application reported Ready")
		}
	}
	t.Logf("drained startup-failing workload Application generation=%d control UID=%s generation=%d", failed.GetGeneration(), stopped.GetUID(), stopped.GetGeneration())
}
