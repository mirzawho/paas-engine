//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func TestResources(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	app := createApplication(t, provision, "resources")
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	control := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": api.ControlName(app.GetUID()), "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": app.GetName(), "namespace": app.GetNamespace(), "uid": string(app.GetUID())}, "intent": "running"}}}
	control, err := provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	ds := admin.AppsV1().Deployments(app.GetNamespace())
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
	acknowledge := reconciliationObserver(t, admin)
	var selector string
	err = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		selector = metav1.FormatLabelSelector(d.Spec.Selector)
		return d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1, nil
	})
	if err != nil {
		t.Fatal("initial workload unavailable", err)
	}
	first, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pods, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil || len(pods.Items) != 1 {
		t.Fatal("initial Pod missing")
	}
	rr := pods.Items[0].Spec.Containers[0].Resources
	for _, v := range []struct {
		got  resource.Quantity
		want string
	}{{*rr.Requests.Cpu(), "100m"}, {*rr.Limits.Cpu(), "250m"}, {*rr.Requests.Memory(), "64Mi"}, {*rr.Limits.Memory(), "128Mi"}} {
		if v.got.Cmp(resource.MustParse(v.want)) != 0 {
			t.Fatal("Pod resource mismatch", v.want)
		}
	}
	beforeRS, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil || len(beforeRS.Items) != 1 {
		t.Fatal("initial ReplicaSet missing")
	}
	changed, err := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"0.1"}}}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	acknowledge(changed, "deployment unchanged")
	stable, err := ds.Get(ctx, name, metav1.GetOptions{})
	afterRS, e := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil || e != nil || stable.ResourceVersion != first.ResourceVersion || !reflect.DeepEqual(stable.Spec.Template, first.Spec.Template) || len(afterRS.Items) != 1 || beforeRS.Items[0].UID != afterRS.Items[0].UID {
		t.Fatal("equivalent CPU caused workload write or rollout")
	}
	for _, patch := range []string{`{"spec":{"resources":{"requests":{"cpu":null}}}}`, `{"spec":{"resources":{"limits":{"memory":null}}}}`, `{"spec":{"resources":{"requests":{"cpu":1}}}}`, `{"spec":{"resources":{"limits":{"memory":128}}}}`, `{"spec":{"resources":{"requests":{"cpu":"-1"}}}}`, `{"spec":{"resources":{"requests":{"memory":"512MB"}}}}`, `{"spec":{"resources":{"requests":{"cpu":"99m"}}}}`, `{"spec":{"resources":{"requests":{"memory":"63Mi"}}}}`, `{"spec":{"resources":{"limits":{"cpu":"0"}}}}`} {
		_, err = objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{})
		if !apierrors.IsInvalid(err) && !apierrors.IsBadRequest(err) && !strings.Contains(err.Error(), "denied the request") {
			t.Fatalf("expected validation rejection, got %v", err)
		}
		current, e := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		if e != nil || current.GetGeneration() != changed.GetGeneration() || !reflect.DeepEqual(current.Object["spec"], changed.Object["spec"]) {
			t.Fatal("rejected update changed stored spec")
		}
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil || !reflect.DeepEqual(d.Spec.Template, first.Spec.Template) {
			t.Fatal("rejected update changed workload")
		}
	}
	// Block only the surge, then remove the constraint without a spec edit.
	quotas := admin.CoreV1().ResourceQuotas(app.GetNamespace())
	quota, err := quotas.Create(ctx, &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "resources-surge"},
		Spec:       corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{corev1.ResourcePods: resource.MustParse("1")}},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deleteQuota := func(ctx context.Context) error {
		return quotas.Delete(ctx, quota.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &quota.UID}})
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := deleteQuota(ctx); err != nil && !apierrors.IsNotFound(err) {
			t.Error(err)
		}
	})
	err = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		q, err := quotas.Get(ctx, quota.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		return q.Status.Used.Pods().Value() >= 1 && q.Status.Hard.Pods().Value() == 1, nil
	})
	if err != nil {
		t.Fatal("quota not active", err)
	}
	// Distinct decimal and binary memory amounts must each produce a rollout.
	previousSets := len(beforeRS.Items)
	for _, memory := range []string{"512M", "512Mi"} {
		patch := `{"spec":{"resources":{"requests":{"memory":"` + memory + `"},"limits":{"memory":"512Mi"}}}}`
		target, e := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{})
		if e != nil {
			t.Fatal(e)
		}
		if memory == "512M" {
			e = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
				sets, err := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
				if err != nil {
					return false, err
				}
				for _, rs := range sets.Items {
					if rs.Spec.Template.Spec.Containers[0].Resources.Requests.Memory().Cmp(resource.MustParse(memory)) != 0 {
						continue
					}
					for _, condition := range rs.Status.Conditions {
						if condition.Type == "ReplicaFailure" && condition.Status == corev1.ConditionTrue && condition.Reason == "FailedCreate" && strings.Contains(condition.Message, "exceeded quota") {
							return true, nil
						}
					}
				}
				return false, nil
			})
			if e != nil {
				t.Fatal("expected surge quota failure", e)
			}
			blocked, err := ds.Get(ctx, name, metav1.GetOptions{})
			if err != nil || blocked.Status.AvailableReplicas != 1 {
				t.Fatal("quota rejection changed available capacity")
			}
			if err := deleteQuota(ctx); err != nil {
				t.Fatal(err)
			}
			t.Logf("quota blocked surge at Application generation=%d", target.GetGeneration())
		}
		e = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
			d, err := ds.Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return false, nil
			}
			if d.UID != first.UID || d.Generation <= stable.Generation || d.Status.ObservedGeneration < d.Generation || d.Status.AvailableReplicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.Replicas != 1 {
				return false, nil
			}
			if d.Spec.Template.Spec.Containers[0].Resources.Requests.Memory().Cmp(resource.MustParse(memory)) != 0 {
				return false, nil
			}
			list, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
			if err != nil {
				return false, err
			}
			for _, pod := range list.Items {
				if pod.DeletionTimestamp != nil || len(pod.Spec.Containers) != 1 || pod.Status.Phase != corev1.PodRunning {
					continue
				}
				res := pod.Spec.Containers[0].Resources
				if res.Requests.Memory().Cmp(resource.MustParse(memory)) != 0 {
					continue
				}
				if res.Limits.Memory().Cmp(resource.MustParse("512Mi")) != 0 || res.Requests.Cpu().Cmp(resource.MustParse("100m")) != 0 || res.Limits.Cpu().Cmp(resource.MustParse("250m")) != 0 {
					return false, fmt.Errorf("recovered Pod did not receive all four quantities")
				}
				stable = d
				return true, nil
			}
			return false, nil
		})
		if e != nil {
			t.Fatalf("memory rollout %s generation %d: %v", memory, target.GetGeneration(), e)
		}
		sets, e := admin.AppsV1().ReplicaSets(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil || len(sets.Items) <= previousSets {
			t.Fatal("memory change did not create ReplicaSet")
		}
		stored, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		if err != nil || stored.GetGeneration() != target.GetGeneration() || !reflect.DeepEqual(stored.Object["spec"], target.Object["spec"]) {
			t.Fatal("rollout required an unexpected configuration change")
		}
		previousSets = len(sets.Items)
		t.Logf("memory=%s application generation=%d deployment generation=%d replicasets=%d all four Pod quantities verified", memory, target.GetGeneration(), stable.Generation, len(sets.Items))
	}
	t.Logf("equivalent CPU preserved ReplicaSet %s and template hash %s", beforeRS.Items[0].UID, beforeRS.Items[0].Labels["pod-template-hash"])
	// An accepted but unschedulable amount must reach the Pod unchanged.
	huge, err := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"1000000"},"limits":{"cpu":"1000000"}}}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 3*time.Minute, true, func(ctx context.Context) (bool, error) {
		list, e := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
		if e != nil {
			return false, e
		}
		for _, p := range list.Items {
			for _, c := range p.Status.Conditions {
				if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason == "Unschedulable" && p.Spec.Containers[0].Resources.Requests.Cpu().Cmp(resource.MustParse("1000000")) == 0 {
					return true, nil
				}
			}
		}
		return false, nil
	})
	if err != nil {
		t.Fatal("no unschedulable Pod evidence", err)
	}
	t.Logf("Unschedulable request observed for generation=%d", huge.GetGeneration())
	stored, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
	if err != nil || !reflect.DeepEqual(stored.Object["spec"], huge.Object["spec"]) {
		t.Fatal("scheduling changed desired resources")
	}
	recoveredApp, err := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"100m"},"limits":{"cpu":"250m"}}}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		if d.Status.ObservedGeneration < d.Generation || d.Status.AvailableReplicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.Replicas != 1 || d.Spec.Template.Spec.Containers[0].Resources.Requests.Cpu().Cmp(resource.MustParse("100m")) != 0 {
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		t.Fatalf("valid target did not recover: %v", err)
	}
	t.Logf("scheduling recovery application generation=%d", recoveredApp.GetGeneration())
	// Only the management identity changes intent; editing while stopped leaves the control untouched.
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "fixture-resources-manager"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, ResourceNames: []string{control.GetName()}, Verbs: []string{"get", "patch"}}}}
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
	err = wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		_, e := managed.Get(ctx, control.GetName(), metav1.GetOptions{})
		return e == nil, nil
	})
	if err != nil {
		t.Fatal("management grant unavailable")
	}
	// Use the documented management preconditions, including the live binding.
	current, err := managed.Get(ctx, control.GetName(), metav1.GetOptions{})
	if err != nil || current.GetUID() != control.GetUID() || !reflect.DeepEqual(current.Object["spec"], control.Object["spec"]) {
		t.Fatal("control identity or intent changed before stop")
	}
	patch, err := json.Marshal([]map[string]any{
		{"op": "test", "path": "/metadata/uid", "value": current.GetUID()},
		{"op": "test", "path": "/metadata/resourceVersion", "value": current.GetResourceVersion()},
		{"op": "test", "path": "/spec/applicationRef", "value": current.Object["spec"].(map[string]any)["applicationRef"]},
		{"op": "replace", "path": "/spec/intent", "value": "stopped"},
	})
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := managed.Patch(ctx, control.GetName(), types.JSONPatchType, patch, metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 2*time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := ds.Get(ctx, name, metav1.GetOptions{})
		return e == nil && d.Spec.Replicas != nil && *d.Spec.Replicas == 0, nil
	})
	if err != nil {
		t.Fatal("stop not applied", err)
	}
	stoppedDeployment, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	latest, err := objects.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"resources":{"requests":{"cpu":"100m","memory":"512M"},"limits":{"cpu":"250m","memory":"512Mi"}}}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	acknowledge(latest, "deployment remains stopped")
	still, err := ds.Get(ctx, name, metav1.GetOptions{})
	if err != nil || *still.Spec.Replicas != 0 || !reflect.DeepEqual(still.Spec.Template, stoppedDeployment.Spec.Template) {
		t.Fatal("stopped resource edit activated template")
	}
	same, err := managed.Get(ctx, control.GetName(), metav1.GetOptions{})
	if err != nil || same.GetResourceVersion() != stopped.GetResourceVersion() {
		t.Fatal("resource edit mutated control")
	}
	t.Logf("application generation=%d stopped control UID=%s generation=%d deployment generation=%d", latest.GetGeneration(), stopped.GetUID(), stopped.GetGeneration(), still.Generation)
}
