package controller

import (
	"context"
	"errors"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type drainObservation struct {
	complete       bool
	active         bool
	targetObserved bool
}

// A selector alone can miss a descendant whose labels changed. Read the
// project namespace and follow controller UIDs, treating matching labels
// with an incomplete ownership chain as uncertainty.
func (r *ApplicationReconciler) observeDrain(ctx context.Context, app *api.Application, deployment *appsv1.Deployment) (drainObservation, error) {
	var out drainObservation
	if deployment != nil {
		if err := VerifyOwned(deployment, app); err != nil {
			return out, err
		}
		if deployment.DeletionTimestamp != nil {
			return out, errDeletingDeployment
		}
		if deployment.UID == "" {
			return out, errTargetChanged
		}
		if replicaCount(deployment.Spec.Replicas) != 0 || deployment.Status.Replicas != 0 ||
			deployment.Status.ReadyReplicas != 0 || deployment.Status.AvailableReplicas != 0 || deployment.Status.UpdatedReplicas != 0 {
			out.active = true
			return out, nil
		}
		if deployment.Status.ObservedGeneration < deployment.Generation ||
			(deployment.Status.TerminatingReplicas != nil && *deployment.Status.TerminatingReplicas != 0) {
			return out, nil
		}
	}

	var sets appsv1.ReplicaSetList
	if err := r.Reader.List(ctx, &sets, client.InNamespace(app.Namespace)); err != nil {
		return out, errors.New("cannot verify ReplicaSet drain")
	}
	owned := make(map[types.UID]string)
	for i := range sets.Items {
		rs := &sets.Items[i]
		owner := metav1.GetControllerOf(rs)
		if deployment == nil || owner == nil || owner.UID != deployment.UID {
			if rs.Labels[applicationUIDLabel] == string(app.UID) {
				return out, conflict(rs, "ControllerMismatch")
			}
			continue
		}
		if !isControllerOwner(owner, appsv1.SchemeGroupVersion.String(), "Deployment", deployment.Name, deployment.UID) || rs.UID == "" {
			return out, conflict(rs, "ControllerMismatch")
		}
		owned[rs.UID] = rs.Name
		if replicaCount(rs.Spec.Replicas) != 0 || rs.Status.Replicas != 0 || rs.Status.ReadyReplicas != 0 ||
			rs.Status.AvailableReplicas != 0 || rs.Status.FullyLabeledReplicas != 0 {
			out.active = true
			return out, nil
		}
		if rs.Status.ObservedGeneration < rs.Generation || (rs.Status.TerminatingReplicas != nil && *rs.Status.TerminatingReplicas != 0) {
			return out, nil
		}
		if sameDeploymentTemplate(&rs.Spec.Template, &deployment.Spec.Template) {
			if out.targetObserved {
				return out, conflict(rs, "MultipleTargetReplicaSets")
			}
			out.targetObserved = rs.DeletionTimestamp == nil
		}
	}

	var pods corev1.PodList
	if err := r.Reader.List(ctx, &pods, client.InNamespace(app.Namespace)); err != nil {
		return out, errors.New("cannot verify Pod drain")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		name, found := "", false
		if owner != nil {
			name, found = owned[owner.UID]
		}
		if !found && pod.Labels[applicationUIDLabel] != string(app.UID) {
			continue
		}
		if !found || !isControllerOwner(owner, appsv1.SchemeGroupVersion.String(), "ReplicaSet", name, owner.UID) {
			return out, conflict(pod, "ControllerMismatch")
		}
		// Even a terminal or terminating Pod blocks a completed drain.
		out.active = pod.DeletionTimestamp == nil && pod.Status.Phase != corev1.PodUnknown &&
			pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed
		return out, nil
	}
	out.complete = true
	return out, nil
}

func (r *ApplicationReconciler) observeStoppedTarget(ctx context.Context, app *api.Application, in *assessmentInput) error {
	name, err := ResourceName(app.Name, "deployment")
	if err != nil {
		return err
	}
	var dep appsv1.Deployment
	err = r.Reader.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &dep)
	if apierrors.IsNotFound(err) {
		in.drain, err = r.observeDrain(ctx, app, nil)
		return err
	}
	if err != nil {
		return errors.New("cannot verify stopped Deployment")
	}
	in.deploymentUID, in.deploymentGeneration = dep.UID, dep.Generation
	in.drain, err = r.observeDrain(ctx, app, &dep)
	return err
}
