package controller

import (
	"context"
	"errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestMissingControlAndProtection(t *testing.T) {
	s := runtime.NewScheme()
	if err := api.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "project", UID: "one"}}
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
	allowed = true
	result, err = r.Reconcile(t.Context(), req)
	if err != nil || result.RequeueAfter != 0 {
		t.Fatalf("missing control: %v %v", result, err)
	}
	var controls api.ApplicationControlList
	if err := c.List(t.Context(), &controls); err != nil || len(controls.Items) != 0 {
		t.Fatalf("unexpected control creation: %v", err)
	}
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
	if err := api.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	a := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "team-a", UID: "a"}}
	b := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "team-b", UID: "b"}}
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&api.Application{}).WithObjects(a, b).Build()
	r := &ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(a.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: a.Namespace, Name: a.Name, UID: a.UID}, Intent: api.IntentStopped}}
	if got := r.controlRequests(t.Context(), control); len(got) != 1 || got[0].NamespacedName != client.ObjectKeyFromObject(a) {
		t.Fatalf("matching control: %v", got)
	}
	control.Spec.ApplicationRef.Namespace = b.Namespace
	if got := r.controlRequests(t.Context(), control); len(got) != 0 {
		t.Fatalf("cross-namespace UID accepted: %v", got)
	}
	control.Spec.ApplicationRef.Namespace = ""
	if got := r.controlRequests(t.Context(), control); len(got) != 0 {
		t.Fatalf("empty namespace accepted: %v", got)
	}
	if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "web"}}); err == nil {
		t.Fatal("empty namespace accepted")
	}
	control.Spec.ApplicationRef.Namespace = a.Namespace
	r.Reader = failingReader{Reader: c, key: client.ObjectKeyFromObject(a)}
	if got := r.controlRequests(t.Context(), control); len(got) != 1 || got[0].NamespacedName != client.ObjectKeyFromObject(a) {
		t.Fatalf("failed identity read did not request a retry: %v", got)
	}
	if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(a)}); err == nil {
		t.Fatal("failed read ignored")
	}
	if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(b)}); err != nil {
		t.Fatalf("other namespace blocked: %v", err)
	}
	r.Reader = c
	if got := r.controlRequests(t.Context(), control); len(got) != 1 {
		t.Fatalf("control did not recover after failed read: %v", got)
	}
	if err := c.Delete(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	replacement := a.DeepCopy()
	replacement.UID = "new"
	replacement.ResourceVersion = ""
	if err := c.Create(t.Context(), replacement); err != nil {
		t.Fatal(err)
	}
	r.Reader = c
	if got := r.controlRequests(t.Context(), control); len(got) != 0 {
		t.Fatalf("stale control accepted: %v", got)
	}
}
