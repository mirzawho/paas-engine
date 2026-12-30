package controller

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const ContainerPortName = "app"
const applicationUIDLabel = "paas.mhmirzaei.ir/application-uid"

// ResourceName uses only the Application name and an explicitly selected role.
func ResourceName(name, role string) (string, error) {
	if len(validation.IsDNS1123Subdomain(name)) != 0 || len(role) > 20 || len(validation.IsDNS1123Label(role)) != 0 {
		return "", fmt.Errorf("invalid application name or resource role")
	}
	prefix := strings.ReplaceAll(name, ".", "-")
	if len(prefix) > 20 {
		prefix = prefix[:20]
	}
	prefix = strings.Trim(prefix, "-")
	digest := sha256.Sum256([]byte(name))
	return fmt.Sprintf("app-%s-%x-%s", prefix, digest[:8], role), nil
}

// SelectorLabels contains only immutable Application identity.
func SelectorLabels(app *api.Application) map[string]string {
	return map[string]string{applicationUIDLabel: string(app.UID), "app.kubernetes.io/managed-by": "paas-engine-operator"}
}

// OwnershipConflict contains only identifiers and a fixed reason code.
type OwnershipConflict struct{ Kind, Namespace, Name, Reason string }

func (e *OwnershipConflict) Error() string {
	return fmt.Sprintf("ownership conflict %s %s/%s: %s", e.Kind, e.Namespace, e.Name, e.Reason)
}
func conflict(obj client.Object, reason string) error {
	kind := obj.GetObjectKind().GroupVersionKind().Kind
	if kind == "" {
		typ := reflect.TypeOf(obj)
		if typ.Kind() == reflect.Pointer {
			kind = typ.Elem().Name()
		}
	}
	return &OwnershipConflict{Kind: kind, Namespace: obj.GetNamespace(), Name: obj.GetName(), Reason: reason}
}

func schemaGroup(version string) (string, error) {
	gv, err := schema.ParseGroupVersion(version)
	return gv.Group, err
}

func VerifyOwned(child client.Object, app *api.Application) error {
	if app.UID == "" || app.Name == "" || app.Namespace == "" || child.GetNamespace() != app.Namespace {
		return conflict(child, "NamespaceOrIdentityMismatch")
	}
	owner := metav1.GetControllerOf(child)
	if owner == nil {
		return conflict(child, "ControllerMissing")
	}
	gv, err := schemaGroup(owner.APIVersion)
	if err != nil || gv != api.GroupVersion.Group || owner.Kind != "Application" || owner.Name != app.Name || owner.UID != app.UID {
		return conflict(child, "ControllerMismatch")
	}
	return nil
}

// EnsureOwnedChild rereads from reader (which must bypass caches) on every
// attempt. mutate must touch only fields owned by the caller and be repeatable.
func EnsureOwnedChild(ctx context.Context, c client.Client, reader client.Reader, scheme *runtime.Scheme, app *api.Application, prototype client.Object, mutate func(client.Object) error) error {
	if prototype.GetNamespace() != app.Namespace || app.UID == "" {
		return conflict(prototype, "NamespaceOrIdentityMismatch")
	}
	for attempt := 0; attempt < 4; attempt++ {
		current := prototype.DeepCopyObject().(client.Object)
		err := reader.Get(ctx, client.ObjectKeyFromObject(prototype), current)
		if apierrors.IsNotFound(err) {
			desired := prototype.DeepCopyObject().(client.Object)
			if len(desired.GetOwnerReferences()) != 0 {
				return conflict(desired, "ControllerAlreadyPresent")
			}
			if err := controllerutil.SetControllerReference(app, desired, scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
				return err
			}
			if err := mutate(desired); err != nil {
				return err
			}
			if client.ObjectKeyFromObject(desired) != client.ObjectKeyFromObject(prototype) {
				return conflict(desired, "IdentityChanged")
			}
			if err := VerifyOwned(desired, app); err != nil {
				return err
			}
			if err := c.Create(ctx, desired); apierrors.IsAlreadyExists(err) {
				continue
			} else {
				return err
			}
		}
		if err != nil {
			return err
		}
		if err := VerifyOwned(current, app); err != nil {
			return err
		}
		base := current.DeepCopyObject().(client.Object)
		if err := mutate(current); err != nil {
			return err
		}
		if client.ObjectKeyFromObject(current) != client.ObjectKeyFromObject(base) || current.GetUID() != base.GetUID() || current.GetResourceVersion() != base.GetResourceVersion() || !reflect.DeepEqual(current.GetOwnerReferences(), base.GetOwnerReferences()) {
			return conflict(current, "IdentityChanged")
		}
		if err := c.Patch(ctx, current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			continue
		} else {
			return err
		}
	}
	return fmt.Errorf("ownership update retries exhausted")
}

// DeleteOwnedChild verifies a fresh object and uses UID and resourceVersion preconditions.
// A failed precondition is returned to the caller for a fresh reconciliation.
func DeleteOwnedChild(ctx context.Context, c client.Client, reader client.Reader, app *api.Application, prototype client.Object) error {
	current := prototype.DeepCopyObject().(client.Object)
	if err := reader.Get(ctx, client.ObjectKeyFromObject(prototype), current); err != nil {
		return client.IgnoreNotFound(err)
	}
	return client.IgnoreNotFound(deleteReadChild(ctx, c, app, current))
}

// Use the exact object that was read before the caller checked its target.
// A second GET here would reopen the window for a superseding intent.
func deleteReadChild(ctx context.Context, c client.Client, app *api.Application, current client.Object) error {
	if err := VerifyOwned(current, app); err != nil {
		return err
	}
	uid, rv := current.GetUID(), current.GetResourceVersion()
	if uid == "" || rv == "" {
		return conflict(current, "MissingIdentity")
	}
	return c.Delete(ctx, current, client.Preconditions{UID: &uid, ResourceVersion: &rv})
}

// VerifyControl checks the canonical protected binding without owner references.
func VerifyControl(control *api.ApplicationControl, app *api.Application) error {
	ref := control.Spec.ApplicationRef
	if app.UID == "" || app.Name == "" || app.Namespace == "" || control.Namespace != api.SystemNamespace || control.Name != api.ControlName(app.UID) || ref.Namespace != app.Namespace || ref.Name != app.Name || ref.UID != app.UID || len(control.OwnerReferences) != 0 || len(control.Finalizers) != 0 || len(control.Labels) != 0 || len(control.Annotations) != 0 {
		return conflict(control, "ControlBindingMismatch")
	}
	return nil
}

// CleanupOrphanControl removes only canonical, ownerless controls whose bound
// Application is authoritatively absent or has a different UID. Retry any
// precondition failure from a fresh read; callers must enforce protection first.
func CleanupOrphanControl(ctx context.Context, c client.Client, reader client.Reader, name string) error {
	var control api.ApplicationControl
	if err := reader.Get(ctx, client.ObjectKey{Namespace: api.SystemNamespace, Name: name}, &control); err != nil {
		return client.IgnoreNotFound(err)
	}
	ref := control.Spec.ApplicationRef
	if ref.Name == "" || ref.Namespace == "" || ref.UID == "" || (control.Spec.Intent != api.IntentRunning && control.Spec.Intent != api.IntentStopped) || name != api.ControlName(ref.UID) || len(control.OwnerReferences) != 0 || len(control.Finalizers) != 0 || len(control.Labels) != 0 || len(control.Annotations) != 0 || control.UID == "" || control.ResourceVersion == "" {
		return conflict(&control, "AmbiguousControl")
	}
	var app api.Application
	err := reader.Get(ctx, client.ObjectKey{Namespace: ref.Namespace, Name: ref.Name}, &app)
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if err == nil {
		if app.UID == "" {
			return conflict(&control, "AmbiguousApplication")
		}
		if app.UID == ref.UID {
			return nil
		}
	}
	uid, rv := control.UID, control.ResourceVersion
	return client.IgnoreNotFound(c.Delete(ctx, &control, client.Preconditions{UID: &uid, ResourceVersion: &rv}))
}
