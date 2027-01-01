package controller

import (
	"context"
	"errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestServiceRepairDuringFailedStop(t *testing.T) {
	s := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{api.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme} {
		if err := register(s); err != nil {
			t.Fatal(err)
		}
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "current", Generation: 1}, Spec: testWorkloadSpec()}
	app.Spec.Replicas, app.Spec.Port = new(int32), new(int32(80))
	dep, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	dep.UID, dep.Spec.Replicas = "foreign", new(int32(1))
	svc, err := desiredService(app)
	if err != nil {
		t.Fatal(err)
	}
	svc.UID = "service"
	svc.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}
	svc.Spec.ClusterIP = "10.0.0.1"
	svc.Spec.Ports[0].Port = 8080
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&api.Application{}).WithObjects(app, dep, svc).Build()
	r := ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	_, err = r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)})
	var conflict *OwnershipConflict
	if !errors.As(err, &conflict) {
		t.Fatal("expected the Deployment conflict", err)
	}
	var live corev1.Service
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(svc), &live); err != nil || live.UID != svc.UID ||
		live.Spec.ClusterIP != svc.Spec.ClusterIP || live.Spec.Ports[0].Port != 80 {
		t.Fatal("Service repair did not preserve the owned allocation", err)
	}
	var current appsv1.Deployment
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(dep), &current); err != nil ||
		current.UID != dep.UID || *current.Spec.Replicas != 1 || len(current.OwnerReferences) != 0 {
		t.Fatal("foreign Deployment changed", err)
	}
}

func TestProtectionBeforeReconcile(t *testing.T) {
	s := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{api.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme} {
		if err := register(s); err != nil {
			t.Fatal(err)
		}
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "project", UID: "one"}}
	app.Spec = testWorkloadSpec()
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&api.Application{}).WithObjects(app).Build()
	allowed := false
	r := &ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error {
		if !allowed {
			return errors.New("unprotected")
		}
		return nil
	}}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: app.Namespace, Name: app.Name}}
	result, err := r.Reconcile(t.Context(), req)
	if err != nil || result.RequeueAfter == 0 {
		t.Fatalf("unprotected: %v %v", result, err)
	}
	var deployments appsv1.DeploymentList
	if err := c.List(t.Context(), &deployments); err != nil || len(deployments.Items) != 0 {
		t.Fatalf("workload created without protection: %v", err)
	}
	allowed = true
	result, err = r.Reconcile(t.Context(), req)
	if err != nil || result.RequeueAfter == 0 {
		t.Fatalf("reconcile: %v %v", result, err)
	}
	if err := c.List(t.Context(), &deployments); err != nil || len(deployments.Items) != 1 {
		t.Fatalf("expected immediate workload creation: %v", err)
	}
}

func testWorkloadSpec() api.ApplicationSpec {
	return api.ApplicationSpec{Image: "nginx", Resources: api.Resources{
		Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"},
	}}
}

type blockedReader struct {
	client.Reader
	started chan struct{}
}

func (r blockedReader) Get(ctx context.Context, _ client.ObjectKey, _ client.Object, _ ...client.GetOption) error {
	close(r.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestReconcileCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reader := blockedReader{started: make(chan struct{})}
	r := ApplicationReconciler{Reader: reader, Protected: func(context.Context) error { return nil }}
	finished := make(chan error, 1)
	go func() {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "project", Name: "app"}})
		finished <- err
	}()
	select {
	case <-reader.started:
	case <-time.After(5 * time.Second):
		t.Fatal("reconciliation did not enter the read")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("active reconciliation did not stop")
	}
}

type failingReader struct {
	client.Reader
	key client.ObjectKey
}

func (r failingReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if key == r.key {
		return errors.New("fixture read failure")
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func TestNamespaceIdentity(t *testing.T) {
	s := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{api.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme} {
		if err := register(s); err != nil {
			t.Fatal(err)
		}
	}
	a := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "team-a", UID: "a"}}
	b := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "team-b", UID: "b"}}
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&api.Application{}).WithObjects(a, b).Build()
	r := &ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	a.Spec, b.Spec = testWorkloadSpec(), testWorkloadSpec()
	zero := int32(0)
	a.Spec.Replicas = &zero
	if err := c.Update(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := c.Update(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	for _, app := range []*api.Application{a, b} {
		if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)}); err != nil {
			t.Fatal(err)
		}
	}
	var deployments appsv1.DeploymentList
	if err := c.List(t.Context(), &deployments); err != nil || len(deployments.Items) != 1 || deployments.Items[0].Namespace != b.Namespace {
		t.Fatalf("wrong namespace or replica target: %v", err)
	}
	r.Reader = failingReader{Reader: c, key: client.ObjectKeyFromObject(b)}
	if err := r.verifyTarget(t.Context(), b); err == nil {
		t.Fatal("accepted unreadable target")
	}
	r.Reader = c
	if err := r.verifyTarget(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	b.UID = "replacement"
	if !errors.Is(r.verifyTarget(t.Context(), b), errTargetChanged) {
		t.Fatal("accepted stale target")
	}
}
