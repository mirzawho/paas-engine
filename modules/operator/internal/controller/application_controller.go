package controller

import (
	"context"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	runtimecontroller "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type ApplicationReconciler struct {
	Client    client.Client
	Reader    client.Reader
	Protected func(context.Context) error
}

func (r *ApplicationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if err := r.Protected(ctx); err != nil {
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}
	var app api.Application
	if err := r.Reader.Get(ctx, req.NamespacedName, &app); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	var control api.ApplicationControl
	err := r.Reader.Get(ctx, types.NamespacedName{Namespace: api.SystemNamespace, Name: api.ControlName(app.UID)}, &control)
	if apierrors.IsNotFound(err) {
		return ctrl.Result{}, nil
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	ref := control.Spec.ApplicationRef
	if ref.UID != app.UID || ref.Name != app.Name || ref.Namespace != app.Namespace || (control.Spec.Intent != api.IntentRunning && control.Spec.Intent != api.IntentStopped) {
		return ctrl.Result{}, nil
	}
	// This skeleton intentionally makes no workload or status mutations.
	return ctrl.Result{}, nil
}

func (r *ApplicationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// Multiple manager instances may run in one process in integration tests.
	// Metrics are disabled, so the global metric-name collision check is irrelevant.
	skipNameValidation := true
	return ctrl.NewControllerManagedBy(mgr).WithOptions(runtimecontroller.Options{SkipNameValidation: &skipNameValidation}).For(&api.Application{}).Owns(&appsv1.Deployment{}).Watches(&api.ApplicationControl{}, handler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
		c, ok := obj.(*api.ApplicationControl)
		if !ok || c.Namespace != api.SystemNamespace {
			return nil
		}
		return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: c.Spec.ApplicationRef.Namespace, Name: c.Spec.ApplicationRef.Name}}}
	})).Complete(r)
}
