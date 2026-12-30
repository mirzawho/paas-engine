package controller

import (
	"context"
	"fmt"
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

// +kubebuilder:rbac:groups=paas.mhmirzaei.ir,resources=applications,verbs=get;list;watch
// +kubebuilder:rbac:groups=paas.mhmirzaei.ir,resources=applications/status,verbs=get;patch;update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;patch;update;delete
// +kubebuilder:rbac:groups=apps,resources=replicasets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;patch;update;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingwebhookconfigurations,resourceNames=paas-engine-webhook,verbs=get

type ApplicationReconciler struct {
	Client    client.Client
	Reader    client.Reader
	Protected func(context.Context) error
}

func (r *ApplicationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if req.Namespace == "" || req.Name == "" {
		return ctrl.Result{}, fmt.Errorf("application namespace and name are required")
	}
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
	if VerifyControl(&control, &app) != nil || (control.Spec.Intent != api.IntentRunning && control.Spec.Intent != api.IntentStopped) {
		return ctrl.Result{}, nil
	}
	// This skeleton intentionally makes no workload or status mutations.
	return ctrl.Result{}, nil
}

// controlRequests treats events as hints and never binds an old control to a
// replacement Application with the same name. The API reader bypasses the cache.
func (r *ApplicationReconciler) controlRequests(ctx context.Context, obj client.Object) []reconcile.Request {
	c, ok := obj.(*api.ApplicationControl)
	if !ok || c.Namespace != api.SystemNamespace {
		return nil
	}
	ref := c.Spec.ApplicationRef
	if ref.Namespace == "" || ref.Name == "" || ref.UID == "" || c.Name != api.ControlName(ref.UID) {
		return nil
	}
	key := types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}
	var app api.Application
	if err := r.Reader.Get(ctx, key, &app); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		// The key is only a retry hint, not a binding to this control. Reconcile
		// rereads the Application and looks up control by its live UID. This also
		// preserves retries when the failed event was a control deletion.
		ctrl.LoggerFrom(ctx).Error(err, "cannot verify control event", "namespace", key.Namespace, "name", key.Name)
		return []reconcile.Request{{NamespacedName: key}}
	}
	if app.UID != ref.UID {
		return nil
	}
	return []reconcile.Request{{NamespacedName: key}}
}

// ControlEvents maps each control event through the live identity check.
func (r *ApplicationReconciler) ControlEvents() handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(r.controlRequests)
}

func (r *ApplicationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// Multiple manager instances may run in one process in integration tests.
	skipNameValidation := true
	return ctrl.NewControllerManagedBy(mgr).WithOptions(runtimecontroller.Options{SkipNameValidation: &skipNameValidation}).For(&api.Application{}).Owns(&appsv1.Deployment{}).Watches(&api.ApplicationControl{}, r.ControlEvents()).Complete(r)
}
