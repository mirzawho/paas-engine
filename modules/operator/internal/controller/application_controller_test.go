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
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(app).Build()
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
