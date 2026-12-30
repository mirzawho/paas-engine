package integration

import (
	"context"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func statusApplication(name string) *api.Application {
	return &api.Application{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "project"},
		Spec: api.ApplicationSpec{
			Image: "nginx",
			Resources: api.Resources{
				Requests: api.Quantities{CPU: "100m", Memory: "64Mi"},
				Limits:   api.Quantities{CPU: "250m", Memory: "128Mi"},
			},
		},
	}
}

func statusTestClient(t *testing.T) (client.Client, *api.Application) {
	t.Helper()
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	for _, name := range []string{"project", api.SystemNamespace} {
		if _, err := kube.CoreV1().Namespaces().Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	app := statusApplication("status-test")
	if err := c.Create(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	return c, app
}

func TestStatusSubresource(t *testing.T) {
	c, app := statusTestClient(t)
	originalGeneration := app.Generation
	originalSpec := app.Spec.DeepCopy()
	// Simulate historical status from an earlier control without granting
	// a new control or changing the Application generation.
	app.Status.ObservedGeneration = app.Generation
	app.Status.ObservedControl = &api.ControlObservation{UID: "old", Generation: 3}
	apiMeta.SetStatusCondition(&app.Status.Conditions, metav1.Condition{Type: "Stopped", Status: metav1.ConditionTrue, ObservedGeneration: app.Generation, Reason: "PreviouslyObserved", Message: "Prior control observation"})
	if err := c.Status().Update(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	reconciler := &operator.ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)}
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	var observed api.Application
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(app), &observed); err != nil {
		t.Fatal(err)
	}
	if observed.Generation != originalGeneration || observed.Spec != *originalSpec {
		t.Fatal("status observation changed the Application spec or generation")
	}
	if observed.Status.ObservedGeneration != originalGeneration || observed.Status.ObservedControl != nil {
		t.Fatal("missing-control status did not record the current Application generation and clear control correlation")
	}
	if stopped := apiMeta.FindStatusCondition(observed.Status.Conditions, "Stopped"); stopped == nil || stopped.Status != metav1.ConditionUnknown || stopped.ObservedGeneration != originalGeneration {
		t.Fatal("a missing control retained stale termination evidence")
	}
	condition := apiMeta.FindStatusCondition(observed.Status.Conditions, "Ready")
	if condition == nil || condition.Status != metav1.ConditionFalse || condition.Reason != "Progressing" || condition.ObservedGeneration != originalGeneration {
		t.Fatalf("unexpected Ready observation: %#v", condition)
	}
	resourceVersion := observed.ResourceVersion
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(app), &observed); err != nil {
		t.Fatal(err)
	}
	if observed.ResourceVersion != resourceVersion {
		t.Fatal("unchanged status observation performed an API write")
	}
	// A previous writer may have left a condition without a correlation.
	// Even when both shared observation fields stay unchanged, it is stale.
	apiMeta.SetStatusCondition(&observed.Status.Conditions, metav1.Condition{Type: "Stopped", Status: metav1.ConditionTrue, ObservedGeneration: observed.Generation, Reason: "PreviouslyObserved", Message: "Prior control observation"})
	if err := c.Status().Update(t.Context(), &observed); err != nil {
		t.Fatal(err)
	}
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), request.NamespacedName, &observed); err != nil {
		t.Fatal(err)
	}
	stopped := apiMeta.FindStatusCondition(observed.Status.Conditions, "Stopped")
	if observed.Status.ObservedControl != nil || stopped == nil || stopped.Status != metav1.ConditionUnknown || stopped.ObservedGeneration != observed.Generation {
		t.Fatal("uncorrelated Stopped evidence survived a missing control")
	}
}

func TestStatusConflict(t *testing.T) {
	c, app := statusTestClient(t)
	control := &api.ApplicationControl{
		ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace},
		Spec:       api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}, Intent: api.IntentRunning},
	}
	if err := c.Create(t.Context(), control); err != nil {
		t.Fatal(err)
	}
	reconciler := &operator.ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)}
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	name, err := operator.ResourceName(app.Name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	var deployment appsv1.Deployment
	if err := c.Get(t.Context(), client.ObjectKey{Namespace: app.Namespace, Name: name}, &deployment); err != nil {
		t.Fatal(err)
	}
	one := int32(1)
	hashLabel := "status-test-hash"
	replicaSet := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "status-test-rs", Namespace: app.Namespace, Labels: map[string]string{
			"paas.mhmirzaei.ir/application-uid": string(app.UID), "app.kubernetes.io/managed-by": "paas-engine-operator", "pod-template-hash": hashLabel,
		}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(&deployment, appsv1.SchemeGroupVersion.WithKind("Deployment"))}},
		Spec: appsv1.ReplicaSetSpec{Replicas: &one, Selector: deployment.Spec.Selector.DeepCopy(), Template: *deployment.Spec.Template.DeepCopy()},
	}
	replicaSet.Spec.Template.Labels["pod-template-hash"] = hashLabel
	if err := c.Create(t.Context(), replicaSet); err != nil {
		t.Fatal(err)
	}
	replicaSet.Status = appsv1.ReplicaSetStatus{ObservedGeneration: replicaSet.Generation, Replicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
	if err := c.Status().Update(t.Context(), replicaSet); err != nil {
		t.Fatal(err)
	}
	var currentDeployment appsv1.Deployment
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(&deployment), &currentDeployment); err != nil {
		t.Fatal(err)
	}
	currentDeployment.Status = appsv1.DeploymentStatus{ObservedGeneration: currentDeployment.Generation, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
	if err := c.Status().Update(t.Context(), &currentDeployment); err != nil {
		t.Fatal(err)
	}
	var currentReplicaSet appsv1.ReplicaSet
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(replicaSet), &currentReplicaSet); err != nil {
		t.Fatal(err)
	}
	readyPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "status-test-pod", Namespace: app.Namespace, Labels: currentReplicaSet.Spec.Template.Labels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(&currentReplicaSet, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}},
		Spec: currentReplicaSet.Spec.Template.Spec,
	}
	if err := c.Create(t.Context(), readyPod); err != nil {
		t.Fatal(err)
	}
	readyPod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
	if err := c.Status().Update(t.Context(), readyPod); err != nil {
		t.Fatal(err)
	}
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	var readyApplication api.Application
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(app), &readyApplication); err != nil {
		t.Fatal(err)
	}
	if condition := apiMeta.FindStatusCondition(readyApplication.Status.Conditions, "Ready"); condition == nil || condition.Status != metav1.ConditionTrue || condition.ObservedGeneration != readyApplication.Generation {
		t.Fatal("could not prepare a current Ready assessment for the race")
	}
	if readyApplication.Status.ObservedControl == nil || readyApplication.Status.ObservedControl.Generation != control.Generation {
		t.Fatal("prepared Ready status lacks its control correlation")
	}
	// Even if Kubernetes counters still look healthy, an out-of-contract
	// command is not the workload the Application requested.
	drift := currentDeployment.DeepCopy()
	drift.Spec.Template.Spec.Containers[0].Command = []string{"sleep", "3600"}
	if err := c.Update(t.Context(), drift); err != nil {
		t.Fatal(err)
	}
	drift.Status.ObservedGeneration = drift.Generation
	if err := c.Status().Update(t.Context(), drift); err != nil {
		t.Fatal(err)
	}
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	var changed api.Application
	if err := c.Get(t.Context(), request.NamespacedName, &changed); err != nil {
		t.Fatal(err)
	}
	if cond := apiMeta.FindStatusCondition(changed.Status.Conditions, "Ready"); cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "Progressing" {
		t.Fatal("changed command was certified Ready")
	}
	drift.Spec.Template.Spec.Containers[0].Command = nil
	if err := c.Update(t.Context(), drift); err != nil {
		t.Fatal(err)
	}
	drift.Status.ObservedGeneration = drift.Generation
	if err := c.Status().Update(t.Context(), drift); err != nil {
		t.Fatal(err)
	}
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), request.NamespacedName, &readyApplication); err != nil {
		t.Fatal(err)
	}
	if cond := apiMeta.FindStatusCondition(readyApplication.Status.Conditions, "Ready"); cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatal("restored target did not recover readiness")
	}
	var currentControl api.ApplicationControl
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(control), &currentControl); err != nil {
		t.Fatal(err)
	}
	currentControl.Spec.Intent = api.IntentStopped
	if err := c.Update(t.Context(), &currentControl); err != nil {
		t.Fatal(err)
	}
	currentControl.Spec.Intent = api.IntentRunning
	if err := c.Update(t.Context(), &currentControl); err != nil {
		t.Fatal(err)
	}
	if currentControl.Generation <= readyApplication.Status.ObservedControl.Generation {
		t.Fatal("control revision did not advance for the status race")
	}

	tracing := &statusSpecRaceClient{Client: c, key: client.ObjectKeyFromObject(app)}
	reconciler.Client = tracing
	result, err := reconciler.Reconcile(t.Context(), request)
	if !tracing.used || !apierrors.IsConflict(tracing.patchErr) {
		t.Fatalf("expected a real status patch conflict, got %v", tracing.patchErr)
	}
	if err != nil || result.RequeueAfter == 0 {
		t.Fatal("expected the stale status assessment to be discarded after the spec update")
	}
	var current api.Application
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(app), &current); err != nil {
		t.Fatal(err)
	}
	if !equality.Semantic.DeepEqual(current.Status, readyApplication.Status) {
		t.Fatal("the losing patch changed the previous status or control observation")
	}
	if current.Generation != app.Generation+1 || current.Spec.Image != "nginx:updated" {
		t.Fatal("concurrent spec update was not preserved")
	}
	if condition := apiMeta.FindStatusCondition(current.Status.Conditions, "Ready"); condition == nil || condition.ObservedGeneration == current.Generation || current.Status.ObservedGeneration == current.Generation {
		t.Fatal("stale status patch was correlated with the newer Application generation")
	}
	reconciler.Client = c
	if _, err := reconciler.Reconcile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(app), &current); err != nil {
		t.Fatal(err)
	}
	if condition := apiMeta.FindStatusCondition(current.Status.Conditions, "Ready"); condition == nil || condition.Status != metav1.ConditionFalse || condition.ObservedGeneration != current.Generation || current.Status.ObservedGeneration != current.Generation {
		t.Fatal("new Application generation retained stale Ready evidence")
	}
}

type statusSpecRaceClient struct {
	client.Client
	key      client.ObjectKey
	used     bool
	patchErr error
}

func (c *statusSpecRaceClient) Status() client.SubResourceWriter {
	return &statusSpecRaceWriter{SubResourceWriter: c.Client.Status(), race: c}
}

type statusSpecRaceWriter struct {
	client.SubResourceWriter
	race *statusSpecRaceClient
}

func (w *statusSpecRaceWriter) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	if !w.race.used {
		w.race.used = true
		var current api.Application
		if err := w.race.Client.Get(ctx, w.race.key, &current); err != nil {
			return err
		}
		current.Spec.Image = "nginx:updated"
		if err := w.race.Client.Update(ctx, &current); err != nil {
			return err
		}
	}
	w.race.patchErr = w.SubResourceWriter.Patch(ctx, obj, patch, opts...)
	return w.race.patchErr
}
