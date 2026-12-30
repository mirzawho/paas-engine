package controller

import (
	"context"
	"errors"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// API errors may contain submitted fields. Keep the cause available to the
// caller without putting the API response in the reconciler's error log.
type serviceError struct {
	reason string
	cause  error
}

func (e *serviceError) Error() string { return "Service: " + e.reason }
func (e *serviceError) Unwrap() error { return e.cause }

func serviceFailure(reason string, err error) error {
	var conflict *OwnershipConflict
	if errors.As(err, &conflict) {
		return conflict
	}
	return &serviceError{reason: reason, cause: err}
}

// A Service observation is local to this reconcile. A successful result
// belongs only to the independently observed Application and control revisions.
type serviceObservation struct {
	applicationUID, controlUID               types.UID
	applicationGeneration, controlGeneration int64
	required, changed                        bool
}

func (r *ApplicationReconciler) reconcileService(ctx context.Context, app *api.Application, control *api.ApplicationControl) (serviceObservation, error) {
	changed, err := r.applyService(ctx, app, control)
	if err != nil {
		return serviceObservation{}, err
	}
	if err := r.verifyTarget(ctx, app, control); err != nil {
		return serviceObservation{}, err
	}
	return serviceObservation{
		applicationUID: app.UID, applicationGeneration: app.Generation,
		controlUID: control.UID, controlGeneration: control.Generation, required: app.Spec.Port != nil, changed: changed,
	}, nil
}

func (r *ApplicationReconciler) applyService(ctx context.Context, app *api.Application, control *api.ApplicationControl) (bool, error) {
	desired, err := desiredService(app)
	if err != nil {
		return false, err
	}
	if desired == nil {
		name, err := ResourceName(app.Name, "service")
		if err != nil {
			return false, err
		}
		// Workers can skip the mutation checks if no route exists.
		key := client.ObjectKey{Namespace: app.Namespace, Name: name}
		var current corev1.Service
		if err := r.Reader.Get(ctx, key, &current); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, serviceFailure("ReadFailed", err)
		}
		if current.DeletionTimestamp != nil {
			return false, errTargetChanged
		}
		if err := r.verifyTarget(ctx, app, control); err != nil {
			return false, err
		}
		err = deleteReadChild(ctx, r.Client, app, &current)
		if apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			return false, errTargetChanged
		}
		if err != nil {
			return false, serviceFailure("DeleteFailed", err)
		}
		return true, nil
	}
	for attempt := 0; attempt < 4; attempt++ {
		var current corev1.Service
		err := r.Reader.Get(ctx, client.ObjectKeyFromObject(desired), &current)
		if apierrors.IsNotFound(err) {
			candidate := desired.DeepCopy()
			if err := controllerutil.SetControllerReference(app, candidate, r.Client.Scheme(), controllerutil.WithBlockOwnerDeletion(false)); err != nil {
				return false, serviceFailure("OwnerReferenceFailed", err)
			}
			if err := r.verifyTarget(ctx, app, control); err != nil {
				return false, err
			}
			if err := r.Client.Create(ctx, candidate); apierrors.IsAlreadyExists(err) {
				continue
			} else if err != nil {
				return false, serviceFailure("CreateFailed", err)
			}
			return true, nil
		}
		if err != nil {
			return false, serviceFailure("ReadFailed", err)
		}
		if err := VerifyOwned(&current, app); err != nil {
			return false, err
		}
		if current.DeletionTimestamp != nil {
			return false, errTargetChanged
		}
		base := current.DeepCopy()
		projectService(&current, desired)
		if equality.Semantic.DeepEqual(base.Spec, current.Spec) {
			return false, nil
		}
		if err := r.verifyTarget(ctx, app, control); err != nil {
			return false, err
		}
		if err := r.Client.Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return false, serviceFailure("PatchFailed", err)
		}
		return true, nil
	}
	return false, &serviceError{reason: "UpdateRetriesExhausted"}
}
