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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	runtimecontroller "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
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
	if app.DeletionTimestamp != nil {
		return ctrl.Result{}, nil
	}
	var err error
	if replicaCount(app.Spec.Replicas) == 0 {
		err = r.stopDeployment(ctx, &app)
	} else {
		err = r.reconcileDeployment(ctx, &app)
	}
	// Reconcile networking independently, including during a failed stop.
	// Each Service mutation checks the current Application before writing.
	if errors.Is(err, errTargetChanged) {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	observation, serviceErr := r.reconcileService(ctx, &app)
	if errors.Is(serviceErr, errTargetChanged) {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if serviceErr == nil && observation.changed {
		ctrl.LoggerFrom(ctx).Info("service reconciled", "namespace", app.Namespace, "application", app.Name,
			"applicationUID", observation.applicationUID, "generation", observation.applicationGeneration,
			"required", observation.required)
	}
	if serviceErr != nil {
		err = errors.Join(err, serviceErr)
	}
	return r.observeApplication(ctx, &app, err)
}

func (r *ApplicationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// Multiple manager instances may run in one process in integration tests.
	skipNameValidation := true
	return ctrl.NewControllerManagedBy(mgr).WithOptions(runtimecontroller.Options{SkipNameValidation: &skipNameValidation}).For(&api.Application{}).Owns(&appsv1.Deployment{}).Owns(&corev1.Service{}).Complete(r)
}

// errTargetChanged requests a fresh evaluation when the Application target changes.
var errTargetChanged = errors.New("workload target changed")

// Deletion invalidates workload evidence even when the Application remains current. Publish the incomplete observation before retrying.
var errDeletingDeployment = errors.New("owned Deployment is being deleted")

func (r *ApplicationReconciler) verifyTarget(ctx context.Context, app *api.Application) error {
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
	if live.UID != app.UID || live.Generation != app.Generation || replicaCount(live.Spec.Replicas) != replicaCount(app.Spec.Replicas) || live.DeletionTimestamp != nil {
		return errTargetChanged
	}
	return nil
}

// A stop superseding an in-flight create or patch must remove capacity
// without preparing a new template or resolving workload dependencies.
func (r *ApplicationReconciler) stopDeployment(ctx context.Context, app *api.Application) error {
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
		return errDeletingDeployment
	}
	if current.Spec.Replicas != nil && *current.Spec.Replicas == 0 {
		ctrl.LoggerFrom(ctx).Info("deployment remains stopped", "namespace", app.Namespace, "application", app.Name, "generation", app.Generation)
		return nil
	}
	base := current.DeepCopy()
	zero := int32(0)
	current.Spec.Replicas = &zero
	if err := r.verifyTarget(ctx, app); err != nil {
		return err
	}
	if err := r.Client.Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {
		if apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			return errTargetChanged
		}
		return fmt.Errorf("stop deployment: %w", err)
	}
	ctrl.LoggerFrom(ctx).Info("deployment scaled to zero", "namespace", app.Namespace, "application", app.Name, "deployment", name)
	return r.verifyTarget(ctx, app)
}

func (r *ApplicationReconciler) reconcileDeployment(ctx context.Context, app *api.Application) error {
	desired, err := desiredDeployment(app)
	if err != nil {
		return err
	}
	log := ctrl.LoggerFrom(ctx).WithValues("namespace", app.Namespace, "application", app.Name, "deployment", desired.Name)
	for attempt := 0; attempt < 4; attempt++ {
		var current appsv1.Deployment
		err := r.Reader.Get(ctx, client.ObjectKeyFromObject(desired), &current)
		if apierrors.IsNotFound(err) {
			drain, err := r.observeDrain(ctx, app, nil)
			if err != nil || !drain.complete {
				return err
			}
			if err := controllerutil.SetControllerReference(app, desired, r.Client.Scheme(), controllerutil.WithBlockOwnerDeletion(false)); err != nil {
				return err
			}
			if err := r.verifyTarget(ctx, app); err != nil {
				return err
			}
			if err := r.Client.Create(ctx, desired); apierrors.IsAlreadyExists(err) {
				desired.OwnerReferences = nil
				continue
			} else if err != nil {
				return fmt.Errorf("create deployment: %w", err)
			}
			log.Info("deployment created")
			return r.verifyTarget(ctx, app)
		}
		if err != nil {
			return fmt.Errorf("read deployment: %w", err)
		}
		if err := VerifyOwned(&current, app); err != nil {
			return err
		}
		if current.DeletionTimestamp != nil {
			return errDeletingDeployment
		}
		if !equality.Semantic.DeepEqual(current.Spec.Selector, desired.Spec.Selector) {
			return conflict(&current, "SelectorMismatch")
		}
		if err := verifyWorkloadProfile(&current); err != nil {
			return err
		}
		base := current.DeepCopy()
		if replicaCount(current.Spec.Replicas) == 0 {
			// A positive count can arrive while a previous stop is still
			// draining. First stage the latest template at zero, then let
			// Kubernetes observe it and create the matching ReplicaSet.
			drain, err := r.observeDrain(ctx, app, &current)
			if err != nil || !drain.complete {
				return err
			}
			atZero := desired.DeepCopy()
			atZero.Spec.Replicas = base.Spec.Replicas
			if !matchesDeploymentTarget(&current, atZero) {
				projectDeploymentSpec(&current, atZero)
			} else if drain.targetObserved {
				// Only the count may change after the zero target is verified.
				current.Spec.Replicas = desired.Spec.Replicas
			}
		} else {
			projectDeploymentSpec(&current, desired)
		}
		if equality.Semantic.DeepEqual(base.Spec, current.Spec) {
			log.Info("deployment unchanged", "generation", app.Generation)
			return nil
		}
		if err := r.verifyTarget(ctx, app); err != nil {
			return err
		}
		if err := r.Client.Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("patch deployment: %w", err)
		}
		log.Info("deployment updated")
		return r.verifyTarget(ctx, app)
	}
	return fmt.Errorf("deployment update retries exhausted")
}
