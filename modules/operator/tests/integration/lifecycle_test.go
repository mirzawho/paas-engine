package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Exercise the native Scale preconditions with a real API server.
// Only the fixture supplies Kubernetes controller observations. Envtest does
// not run the Deployment controller, scheduler or kubelet.
func TestApplicationScaling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	app := statusApplication("lifecycle")
	app.Namespace = "admission-test"
	app.Spec.Replicas = new(int32)
	if err := actors.writer.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	key := client.ObjectKeyFromObject(app)
	name, err := operator.ResourceName(app.Name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	depKey := client.ObjectKey{Namespace: app.Namespace, Name: name}
	r := operator.ApplicationReconciler{Reader: actors.operator, Client: actors.operator, Protected: func(context.Context) error { return nil }}
	reconcile := func(want metav1.ConditionStatus) *metav1.Condition {
		t.Helper()
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		if err := actors.writer.Get(ctx, key, app); err != nil {
			t.Fatal(err)
		}
		if app.Status.Replicas == nil {
			t.Fatal("missing workload count")
		}
		stopped := apiMeta.FindStatusCondition(app.Status.Conditions, "Stopped")
		ready := apiMeta.FindStatusCondition(app.Status.Conditions, "Ready")
		if app.Status.ObservedGeneration != app.Generation || stopped == nil || stopped.Status != want || stopped.ObservedGeneration != app.Generation ||
			stopped.LastTransitionTime.IsZero() || ready == nil || ready.Status != metav1.ConditionFalse || ready.ObservedGeneration != app.Generation {
			t.Fatalf("unexpected lifecycle assessment: stopped=%v ready=%v", stopped, ready)
		}
		return stopped
	}
	command := func(count int32) {
		t.Helper()
		var current autoscalingv1.Scale
		scale := actors.scaler.SubResource("scale")
		if err := scale.Get(ctx, app, &current); err != nil || current.UID != app.UID || current.ResourceVersion == "" {
			t.Fatal("scale identity", err)
		}
		if current.Spec.Replicas == count {
			return
		}
		payload, err := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": current.UID},
			{"op": "test", "path": "/metadata/resourceVersion", "value": current.ResourceVersion},
			{"op": "add", "path": "/spec/replicas", "value": count},
		})
		if err != nil {
			t.Fatal(err)
		}
		patch := client.RawPatch(types.JSONPatchType, payload)
		if err := scale.Patch(ctx, app.DeepCopy(), patch); err != nil {
			t.Fatal("scale patch", err)
		}
		if err := scale.Patch(ctx, app.DeepCopy(), patch); err == nil {
			t.Fatal("stale scale accepted")
		}
		before := app.Generation
		if err := actors.writer.Get(ctx, key, app); err != nil || app.Spec.Replicas == nil || *app.Spec.Replicas != count || app.Generation != before+1 {
			t.Fatal("scale persistence", err)
		}
	}
	first := reconcile(metav1.ConditionTrue)
	version := app.ResourceVersion
	command(0)
	reconcile(metav1.ConditionTrue)
	if app.ResourceVersion != version {
		t.Fatal("repeated stop changed status")
	}
	var dep appsv1.Deployment
	if err := actors.operator.Get(ctx, depKey, &dep); !apierrors.IsNotFound(err) {
		t.Fatal("initial stop created a Deployment", err)
	}
	three := int32(3)
	app.Spec.Image = "nginx:initial"
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if next := reconcile(metav1.ConditionTrue); !next.LastTransitionTime.Equal(&first.LastTransitionTime) {
		t.Fatal("a stopped configuration edit changed the transition time")
	}
	command(three)
	reconcile(metav1.ConditionFalse)
	if err := actors.operator.Get(ctx, depKey, &dep); err != nil || dep.Spec.Replicas == nil || *dep.Spec.Replicas != three {
		t.Fatal("start did not use the requested count", err)
	}
	originalUID := dep.UID
	// Change only the count and check that the active target keeps its identity.
	template := dep.Spec.Template.DeepCopy()
	one := int32(1)
	for _, count := range []*int32{&one, &three} {
		app.Spec.Replicas = count
		if err := actors.writer.Update(ctx, app); err != nil {
			t.Fatal(err)
		}
		reconcile(metav1.ConditionFalse)
		if err := actors.admin.Get(ctx, depKey, &dep); err != nil || dep.UID != originalUID || *dep.Spec.Replicas != *count ||
			!equality.Semantic.DeepEqual(dep.Spec.Template, *template) {
			t.Fatal("count change replaced the Deployment or changed its template", err)
		}
	}
	zero := int32(0)
	old := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "previous", Namespace: app.Namespace, Labels: dep.Spec.Template.Labels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(&dep, appsv1.SchemeGroupVersion.WithKind("Deployment"))}},
		Spec: appsv1.ReplicaSetSpec{Replicas: &zero, Selector: dep.Spec.Selector.DeepCopy(), Template: *dep.Spec.Template.DeepCopy()},
	}
	if err := actors.admin.Create(ctx, old); err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "terminating", Namespace: app.Namespace, Labels: old.Spec.Template.Labels, Finalizers: []string{"fixture.test/hold"},
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(old, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}},
		Spec: old.Spec.Template.Spec,
	}
	if err := actors.admin.Create(ctx, pod); err != nil {
		t.Fatal(err)
	}
	command(0)
	reconcile(metav1.ConditionFalse)
	if *app.Status.Replicas != 1 {
		t.Fatal("unready Pod was omitted")
	}
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || *dep.Spec.Replicas != 0 {
		t.Fatal("stop did not request zero", err)
	}
	if dep.Status.ObservedGeneration >= dep.Generation {
		t.Fatal("fixture unexpectedly observed the stop before the simulated controller")
	}
	dep.Status.ObservedGeneration = dep.Generation
	if err := actors.admin.Status().Update(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	old.Status.ObservedGeneration = old.Generation
	if err := actors.admin.Status().Update(ctx, old); err != nil {
		t.Fatal(err)
	}
	reconcile(metav1.ConditionFalse)
	// Only the fixture emulates kubelet termination. The finalizer holds
	// the synthetic Pod in the API despite a zero count on both parents.
	if err := actors.admin.Delete(ctx, pod, client.GracePeriodSeconds(0)); err != nil {
		t.Fatal(err)
	}
	if err := actors.admin.Get(ctx, client.ObjectKeyFromObject(pod), pod); err != nil || pod.DeletionTimestamp == nil {
		t.Fatal("fixture Pod did not enter termination", err)
	}
	reconcile(metav1.ConditionFalse)
	if *app.Status.Replicas != 0 {
		t.Fatal("terminating Pod counted as active")
	}
	app.Spec.Image = "nginx:stable"
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	command(three)
	reconcile(metav1.ConditionFalse)
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || *dep.Spec.Replicas != 0 || dep.Spec.Template.Spec.Containers[0].Image != "nginx:initial" {
		t.Fatal("start during drain changed capacity or the existing template", err)
	}
	pod.Finalizers = nil
	if err := actors.admin.Update(ctx, pod); err != nil {
		t.Fatal(err)
	}
	if err := actors.admin.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}); !apierrors.IsNotFound(err) {
		t.Fatal("fixture Pod remains", err)
	}
	// A stop racing the zero-template patch must supersede the start.
	r.Client = deploymentWriteObserver{Client: actors.operator, after: func() {
		command(0)
	}}
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
	r.Client = actors.operator
	if err != nil || result.RequeueAfter == 0 || *app.Spec.Replicas != 0 {
		t.Fatal("superseding stop was ignored", err)
	}
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || *dep.Spec.Replicas != 0 || dep.Spec.Template.Spec.Containers[0].Image != app.Spec.Image {
		t.Fatal("the latest template was not staged at zero", err)
	}
	dep.Status.ObservedGeneration = dep.Generation
	if err := actors.admin.Status().Update(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	reconcile(metav1.ConditionTrue)
	command(three)
	reconcile(metav1.ConditionFalse)
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || *dep.Spec.Replicas != 0 {
		t.Fatal("old ReplicaSet was allowed to restart", err)
	}
	target := old.DeepCopy()
	target.ObjectMeta = metav1.ObjectMeta{Name: "target", Namespace: app.Namespace, Labels: old.Labels, OwnerReferences: old.OwnerReferences}
	target.Spec.Template = *dep.Spec.Template.DeepCopy()
	target.Status = appsv1.ReplicaSetStatus{}
	if err := actors.admin.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	reconcile(metav1.ConditionFalse)
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || *dep.Spec.Replicas != 0 {
		t.Fatal("an unobserved target ReplicaSet was allowed to start", err)
	}
	target.Status.ObservedGeneration = target.Generation
	if err := actors.admin.Status().Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	reconcile(metav1.ConditionFalse)
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || dep.UID != originalUID || *dep.Spec.Replicas != three || dep.Spec.Template.Spec.Containers[0].Image != app.Spec.Image {
		t.Fatal("verified target did not resume at the requested count", err)
	}
	t.Logf("application generation=%d resumed deployment generation=%d", app.Generation, dep.Generation)
}
