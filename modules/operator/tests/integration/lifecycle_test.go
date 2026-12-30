package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Exercise the documented management preconditions with a real API server.
// Only the fixture supplies Kubernetes controller observations. Envtest does
// not run the Deployment controller, scheduler or kubelet.
func TestApplicationControl(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	app := statusApplication("lifecycle")
	app.Namespace = "admission-test"
	if err := actors.provisioner.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	key := client.ObjectKeyFromObject(app)
	name, err := operator.ResourceName(app.Name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	depKey := client.ObjectKey{Namespace: app.Namespace, Name: name}
	control := &api.ApplicationControl{
		ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace},
		Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{
			Namespace: app.Namespace, Name: app.Name, UID: app.UID,
		}, Intent: api.IntentStopped},
	}
	r := operator.ApplicationReconciler{Reader: actors.operator, Client: actors.operator, Protected: func(context.Context) error { return nil }}
	reconcile := func(want metav1.ConditionStatus) *metav1.Condition {
		t.Helper()
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		if err := actors.writer.Get(ctx, key, app); err != nil {
			t.Fatal(err)
		}
		observed := app.Status.ObservedControl
		if control.UID == "" {
			if observed != nil {
				t.Fatal("missing control retained a correlation")
			}
		} else if observed == nil || observed.UID != control.UID || observed.Generation != control.Generation {
			t.Fatal("control correlation does not match the live command")
		}
		stopped := apiMeta.FindStatusCondition(app.Status.Conditions, "Stopped")
		ready := apiMeta.FindStatusCondition(app.Status.Conditions, "Ready")
		if app.Status.ObservedGeneration != app.Generation || stopped == nil || stopped.Status != want || stopped.ObservedGeneration != app.Generation ||
			stopped.LastTransitionTime.IsZero() || ready == nil || ready.Status != metav1.ConditionFalse || ready.ObservedGeneration != app.Generation {
			t.Fatalf("unexpected lifecycle assessment: stopped=%v ready=%v", stopped, ready)
		}
		return stopped
	}
	// A management command is committed separately from the workload result.
	command := func(intent api.Intent) {
		t.Helper()
		var live api.Application
		var current api.ApplicationControl
		if err := actors.writer.Get(ctx, key, &live); err != nil || live.UID != app.UID || live.Generation != app.Generation || live.DeletionTimestamp != nil {
			t.Fatal("could not identify the live Application", err)
		}
		if err := actors.manager.Get(ctx, client.ObjectKeyFromObject(control), &current); err != nil ||
			current.UID != control.UID || current.Generation != control.Generation || current.ResourceVersion == "" ||
			operator.VerifyControl(&current, &live) != nil || current.DeletionTimestamp != nil {
			t.Fatal("could not verify the protected command target", err)
		}
		if current.Spec.Intent == intent {
			return
		}
		payload, err := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": current.UID},
			{"op": "test", "path": "/metadata/resourceVersion", "value": current.ResourceVersion},
			{"op": "test", "path": "/spec/applicationRef", "value": current.Spec.ApplicationRef},
			{"op": "replace", "path": "/spec/intent", "value": intent},
		})
		if err != nil {
			t.Fatal(err)
		}
		patch := client.RawPatch(types.JSONPatchType, payload)
		if err := actors.manager.Patch(ctx, control, patch); err != nil || control.Generation != current.Generation+1 || control.Spec.Intent != intent {
			t.Fatal("command did not commit", err)
		}
		if err := actors.manager.Patch(ctx, control.DeepCopy(), patch); err == nil {
			t.Fatal("stale management command was accepted")
		}
		var persisted api.ApplicationControl
		if err := actors.manager.Get(ctx, client.ObjectKeyFromObject(control), &persisted); err != nil ||
			persisted.UID != control.UID || persisted.ResourceVersion != control.ResourceVersion || persisted.Spec != control.Spec {
			t.Fatal("replayed command changed the protected record", err)
		}
	}
	reconcile(metav1.ConditionUnknown)
	if err := actors.provisioner.Create(ctx, control); err != nil {
		t.Fatal(err)
	}
	first := reconcile(metav1.ConditionTrue)
	version := app.ResourceVersion
	command(api.IntentStopped)
	reconcile(metav1.ConditionTrue)
	if app.ResourceVersion != version {
		t.Fatal("repeated stop changed status")
	}
	var dep appsv1.Deployment
	if err := actors.operator.Get(ctx, depKey, &dep); !apierrors.IsNotFound(err) {
		t.Fatal("initial stop created a Deployment", err)
	}
	three := int32(3)
	app.Spec.Replicas = &three
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if next := reconcile(metav1.ConditionTrue); !next.LastTransitionTime.Equal(&first.LastTransitionTime) {
		t.Fatal("a stopped configuration edit changed the transition time")
	}
	command(api.IntentRunning)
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
	command(api.IntentStopped)
	reconcile(metav1.ConditionUnknown)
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
	reconcile(metav1.ConditionUnknown)
	app.Spec.Image = "nginx:stable"
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	command(api.IntentRunning)
	reconcile(metav1.ConditionFalse)
	if err := actors.admin.Get(ctx, depKey, &dep); err != nil || *dep.Spec.Replicas != 0 || dep.Spec.Template.Spec.Containers[0].Image != "nginx" {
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
		command(api.IntentStopped)
	}}
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
	r.Client = actors.operator
	if err != nil || result.RequeueAfter == 0 || control.Spec.Intent != api.IntentStopped {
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
	command(api.IntentRunning)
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
	t.Logf("application generation=%d control generation=%d resumed deployment generation=%d", app.Generation, control.Generation, dep.Generation)
}
