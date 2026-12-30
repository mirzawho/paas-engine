package controller

import (
	"context"
	"fmt"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// reconcileService returns success only after the current Service operation has
// completed; callers can use that result as input to future readiness assessment.
func (r *ApplicationReconciler) reconcileService(ctx context.Context, app *api.Application, control *api.ApplicationControl) error {
	desired, err := desiredService(app)
	if err != nil {
		return err
	}
	if desired == nil {
		name, err := ResourceName(app.Name, "service")
		if err != nil {
			return err
		}
		// Workers can skip the mutation checks if no route exists.
		key := client.ObjectKey{Namespace: app.Namespace, Name: name}
		var current corev1.Service
		if err := r.Reader.Get(ctx, key, &current); err != nil {
			return client.IgnoreNotFound(err)
		}
		if err := r.verifyTarget(ctx, app, control); err != nil {
			return err
		}
		err = DeleteOwnedChild(ctx, r.Client, r.Reader, app, &current)
		if apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			return errTargetChanged
		}
		if err != nil {
			return fmt.Errorf("delete Service: %w", err)
		}
		return r.verifyTarget(ctx, app, control)
	}
	for attempt := 0; attempt < 4; attempt++ {
		var current corev1.Service
		err := r.Reader.Get(ctx, client.ObjectKeyFromObject(desired), &current)
		if apierrors.IsNotFound(err) {
			candidate := desired.DeepCopy()
			if err := controllerutil.SetControllerReference(app, candidate, r.Client.Scheme(), controllerutil.WithBlockOwnerDeletion(false)); err != nil {
				return err
			}
			if err := r.verifyTarget(ctx, app, control); err != nil {
				return err
			}
			if err := r.Client.Create(ctx, candidate); apierrors.IsAlreadyExists(err) {
				continue
			} else if err != nil {
				return fmt.Errorf("create Service: %w", err)
			}
			return r.verifyTarget(ctx, app, control)
		}
		if err != nil {
			return fmt.Errorf("read Service: %w", err)
		}
		if err := VerifyOwned(&current, app); err != nil {
			return err
		}
		if current.DeletionTimestamp != nil {
			return errTargetChanged
		}
		base := current.DeepCopy()
		projectService(&current, desired)
		if equality.Semantic.DeepEqual(base.Spec, current.Spec) {
			return nil
		}
		if err := r.verifyTarget(ctx, app, control); err != nil {
			return err
		}
		if err := r.Client.Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("patch Service: %w", err)
		}
		return r.verifyTarget(ctx, app, control)
	}
	return fmt.Errorf("Service update retries exhausted")
}
