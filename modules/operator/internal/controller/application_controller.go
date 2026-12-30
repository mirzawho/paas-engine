package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	runtimecontroller "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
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
		ctrl.LoggerFrom(ctx).Info("control missing", "namespace", app.Namespace, "application", app.Name, "generation", app.Generation)
		return ctrl.Result{}, nil
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	if VerifyControl(&control, &app) != nil || (control.Spec.Intent != api.IntentRunning && control.Spec.Intent != api.IntentStopped) {
		return ctrl.Result{}, nil
	}
	if app.DeletionTimestamp != nil || control.DeletionTimestamp != nil {
		return ctrl.Result{}, nil
	}
	if control.Spec.Intent == api.IntentStopped {
		err = r.stopDeployment(ctx, &app, &control)
	} else {
		err = r.reconcileDeployment(ctx, &app, &control)
	}
	// Routing follows the current port even while stopped. Never make a
	// drain depend on a successful Service write.
	if err == nil {
		var observation serviceObservation
		observation, err = r.reconcileService(ctx, &app, &control)
		if err == nil && observation.changed {
			ctrl.LoggerFrom(ctx).Info("service reconciled", "namespace", app.Namespace, "application", app.Name,
				"applicationUID", observation.applicationUID, "generation", observation.applicationGeneration,
				"controlUID", observation.controlUID, "controlGeneration", observation.controlGeneration,
				"required", observation.required)
		}
	}
	if err != nil {
		if errors.Is(err, errTargetChanged) {
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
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
	return ctrl.NewControllerManagedBy(mgr).WithOptions(runtimecontroller.Options{SkipNameValidation: &skipNameValidation}).For(&api.Application{}).Owns(&appsv1.Deployment{}).Owns(&corev1.Service{}).Watches(&api.ApplicationControl{}, r.ControlEvents()).Complete(r)
}

// errTargetChanged requests a fresh evaluation when either protected input changes.
var errTargetChanged = errors.New("workload target changed")

func (r *ApplicationReconciler) verifyTarget(ctx context.Context, app *api.Application, control *api.ApplicationControl) error {
	if err := r.Protected(ctx); err != nil {
		return errTargetChanged
	}
	var live api.Application
	if err := r.Reader.Get(ctx, client.ObjectKeyFromObject(app), &live); err != nil {
		if apierrors.IsNotFound(err) {
			return errTargetChanged
		}
		return err
	}
	if live.UID != app.UID || live.Generation != app.Generation || live.DeletionTimestamp != nil {
		return errTargetChanged
	}
	var current api.ApplicationControl
	if err := r.Reader.Get(ctx, client.ObjectKeyFromObject(control), &current); err != nil {
		if apierrors.IsNotFound(err) {
			return errTargetChanged
		}
		return err
	}
	if VerifyControl(&current, &live) != nil || current.UID != control.UID || current.Generation != control.Generation || current.Spec.Intent != control.Spec.Intent || current.DeletionTimestamp != nil {
		return errTargetChanged
	}
	return nil
}

// A stop superseding an in-flight create or patch must remove capacity
// without preparing a new template. Drain observation and safe restart are
// separate from this write. A subsequent running reconcile keeps zero at zero.
func (r *ApplicationReconciler) stopDeployment(ctx context.Context, app *api.Application, control *api.ApplicationControl) error {
	name, err := ResourceName(app.Name, "deployment")
	if err != nil {
		return err
	}
	var current appsv1.Deployment
	if err := r.Reader.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &current); err != nil {
		return client.IgnoreNotFound(err)
	}
	if err := VerifyOwned(&current, app); err != nil {
		return err
	}
	if current.DeletionTimestamp != nil {
		return nil
	}
	if current.Spec.Replicas != nil && *current.Spec.Replicas == 0 {
		ctrl.LoggerFrom(ctx).Info("deployment remains stopped", "namespace", app.Namespace, "application", app.Name, "generation", app.Generation)
		return nil
	}
	base := current.DeepCopy()
	zero := int32(0)
	current.Spec.Replicas = &zero
	if err := r.verifyTarget(ctx, app, control); err != nil {
		return err
	}
	if err := r.Client.Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {
		if apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			return errTargetChanged
		}
		return fmt.Errorf("stop deployment: %w", err)
	}
	ctrl.LoggerFrom(ctx).Info("deployment scaled to zero", "namespace", app.Namespace, "application", app.Name, "deployment", name)
	return r.verifyTarget(ctx, app, control)
}

func (r *ApplicationReconciler) reconcileDeployment(ctx context.Context, app *api.Application, control *api.ApplicationControl) error {
	desired, err := desiredDeployment(app)
	if err != nil {
		return err
	}
	log := ctrl.LoggerFrom(ctx).WithValues("namespace", app.Namespace, "application", app.Name, "deployment", desired.Name)
	for attempt := 0; attempt < 4; attempt++ {
		var current appsv1.Deployment
		err := r.Reader.Get(ctx, client.ObjectKeyFromObject(desired), &current)
		if apierrors.IsNotFound(err) {
			if err := controllerutil.SetControllerReference(app, desired, r.Client.Scheme(), controllerutil.WithBlockOwnerDeletion(false)); err != nil {
				return err
			}
			if err := r.verifyTarget(ctx, app, control); err != nil {
				return err
			}
			if err := r.Client.Create(ctx, desired); apierrors.IsAlreadyExists(err) {
				desired.OwnerReferences = nil
				continue
			} else if err != nil {
				return fmt.Errorf("create deployment: %w", err)
			}
			log.Info("deployment created")
			return r.verifyTarget(ctx, app, control)
		}
		if err != nil {
			return fmt.Errorf("read deployment: %w", err)
		}
		if err := VerifyOwned(&current, app); err != nil {
			return err
		}
		if current.DeletionTimestamp != nil {
			return errTargetChanged
		}
		// Starting a previously drained workload needs the full lifecycle protocol.
		if current.Spec.Replicas != nil && *current.Spec.Replicas == 0 {
			return nil
		}
		if !equality.Semantic.DeepEqual(current.Spec.Selector, desired.Spec.Selector) {
			return conflict(&current, "SelectorMismatch")
		}
		if err := verifyWorkloadProfile(&current); err != nil {
			return err
		}
		base := current.DeepCopy()
		current.Spec.Replicas = desired.Spec.Replicas
		current.Spec.Strategy = desired.Spec.Strategy
		current.Spec.MinReadySeconds = desired.Spec.MinReadySeconds
		current.Spec.ProgressDeadlineSeconds = desired.Spec.ProgressDeadlineSeconds
		current.Spec.RevisionHistoryLimit = desired.Spec.RevisionHistoryLimit
		if current.Spec.Template.Labels == nil {
			current.Spec.Template.Labels = map[string]string{}
		}
		for k, v := range desired.Spec.Template.Labels {
			current.Spec.Template.Labels[k] = v
		}
		current.Spec.Template.Spec.HostNetwork = false
		current.Spec.Template.Spec.HostPID = false
		current.Spec.Template.Spec.HostIPC = false
		current.Spec.Template.Spec.ServiceAccountName = desired.Spec.Template.Spec.ServiceAccountName
		current.Spec.Template.Spec.DeprecatedServiceAccount = desired.Spec.Template.Spec.DeprecatedServiceAccount
		current.Spec.Template.Spec.AutomountServiceAccountToken = desired.Spec.Template.Spec.AutomountServiceAccountToken
		current.Spec.Template.Spec.TerminationGracePeriodSeconds = desired.Spec.Template.Spec.TerminationGracePeriodSeconds
		// Preserve API defaults while projecting the managed container fields.
		if len(current.Spec.Template.Spec.Containers) != 1 || current.Spec.Template.Spec.Containers[0].Name != "app" {
			current.Spec.Template.Spec.Containers = desired.Spec.Template.Spec.Containers
		} else {
			c, want := &current.Spec.Template.Spec.Containers[0], desired.Spec.Template.Spec.Containers[0]
			c.Image, c.ImagePullPolicy, c.Ports = want.Image, want.ImagePullPolicy, want.Ports
			if c.SecurityContext == nil {
				c.SecurityContext = &corev1.SecurityContext{}
			}
			c.SecurityContext.Privileged = want.SecurityContext.Privileged
			c.SecurityContext.AllowPrivilegeEscalation = want.SecurityContext.AllowPrivilegeEscalation
			c.SecurityContext.SeccompProfile = want.SecurityContext.SeccompProfile
			c.StartupProbe, c.ReadinessProbe = want.StartupProbe, want.ReadinessProbe
			if c.Resources.Requests == nil {
				c.Resources.Requests = corev1.ResourceList{}
			}
			if c.Resources.Limits == nil {
				c.Resources.Limits = corev1.ResourceList{}
			}
			for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
				c.Resources.Requests[name] = want.Resources.Requests[name]
				c.Resources.Limits[name] = want.Resources.Limits[name]
			}
		}
		if equality.Semantic.DeepEqual(base.Spec, current.Spec) {
			log.Info("deployment unchanged", "generation", app.Generation)
			return nil
		}
		if err := r.verifyTarget(ctx, app, control); err != nil {
			return err
		}
		if err := r.Client.Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("patch deployment: %w", err)
		}
		log.Info("deployment updated")
		return r.verifyTarget(ctx, app, control)
	}
	return fmt.Errorf("deployment update retries exhausted")
}
