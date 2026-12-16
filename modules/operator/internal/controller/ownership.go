package controller

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errOwnershipConflict = errors.New("resource ownership conflict")

func checkOwnership(resource, application metav1.Object) error {
	if application.GetUID() == "" {
		return fmt.Errorf("%w: cannot establish ownership without an Application UID", errOwnershipConflict)
	}
	if resource.GetNamespace() != application.GetNamespace() {
		return fmt.Errorf("%w: resource and Application namespaces differ", errOwnershipConflict)
	}
	owner := metav1.GetControllerOf(resource)
	if owner == nil {
		return fmt.Errorf("%w: resource has no controller owner", errOwnershipConflict)
	}
	groupVersion, err := schema.ParseGroupVersion(owner.APIVersion)
	if err != nil || groupVersion.Group != "paas.mhmirzaei.ir" || groupVersion.Version == "" || owner.Kind != "Application" {
		return fmt.Errorf("%w: resource controller is not an Application in the expected API group", errOwnershipConflict)
	}
	if owner.UID != application.GetUID() || owner.Name != application.GetName() {
		return fmt.Errorf("%w: resource controller does not identify this Application", errOwnershipConflict)
	}
	return nil
}

func (r *Reconciler) deleteOwnedResource(ctx context.Context, application metav1.Object, resource client.Object) error {
	if err := checkOwnership(resource, application); err != nil {
		return err
	}
	uid, version := resource.GetUID(), resource.GetResourceVersion()
	if resource.GetDeletionTimestamp() == nil {
		if err := r.Delete(ctx, resource, client.Preconditions{UID: &uid, ResourceVersion: &version}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete owned resource: %w", err)
		}
	}
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	remaining := resource.DeepCopyObject().(client.Object)
	if err := reader.Get(ctx, client.ObjectKeyFromObject(resource), remaining); apierrors.IsNotFound(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("confirm owned resource deletion: %w", err)
	}
	if err := checkOwnership(remaining, application); err != nil {
		return fmt.Errorf("resource replaced during deletion: %w", err)
	}
	if remaining.GetUID() != uid {
		return errors.New("owned resource was replaced during deletion")
	}
	return errors.New("owned resource deletion is pending")
}
