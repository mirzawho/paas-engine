package controller

import (
	"context"
	"errors"
	"strings"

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
	replicas       *int32
}

type workloadInventory struct {
	sets     map[types.UID]*appsv1.ReplicaSet
	pods     []*corev1.Pod
	replicas *int32
}

// Read the namespace rather than relying on selectors that can miss a
// descendant with changed labels. Require a complete controller UID chain
// before publishing a count, including when the Deployment is absent.
func (r *ApplicationReconciler) observeWorkload(ctx context.Context, app *api.Application, deployment *appsv1.Deployment) (workloadInventory, error) {
	inventory := workloadInventory{sets: make(map[types.UID]*appsv1.ReplicaSet)}
	deploymentName, err := ResourceName(app.Name, "deployment")
	if err != nil {
		return inventory, err
	}
	if deployment != nil {
		if err := VerifyOwned(deployment, app); err != nil {
			return inventory, err
		}
		if deployment.DeletionTimestamp != nil {
			return inventory, errDeletingDeployment
		}
		if deployment.UID == "" {
			return inventory, errTargetChanged
		}
	}
	var sets appsv1.ReplicaSetList
	if err := r.Reader.List(ctx, &sets, client.InNamespace(app.Namespace)); err != nil {
		return inventory, errors.New("cannot verify workload ReplicaSets")
	}
	for i := range sets.Items {
		rs := &sets.Items[i]
		owner := metav1.GetControllerOf(rs)
		if deployment == nil || owner == nil || owner.UID != deployment.UID {
			// A matching parent name can expose an orphan even after the
			// workload labels were removed. It never proves ownership.
			if rs.Labels[applicationUIDLabel] == string(app.UID) ||
				(owner != nil && owner.Kind == "Deployment" && owner.Name == deploymentName) {
				return inventory, conflict(rs, "ControllerMismatch")
			}
			continue
		}
		if !isControllerOwner(owner, appsv1.SchemeGroupVersion.String(), "Deployment", deployment.Name, deployment.UID) || rs.UID == "" {
			return inventory, conflict(rs, "ControllerMismatch")
		}
		inventory.sets[rs.UID] = rs
	}
	var pods corev1.PodList
	if err := r.Reader.List(ctx, &pods, client.InNamespace(app.Namespace)); err != nil {
		return inventory, errors.New("cannot verify workload Pods")
	}
	var count int32
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		var rs *appsv1.ReplicaSet
		if owner != nil {
			rs = inventory.sets[owner.UID]
		}
		if rs == nil && pod.Labels[applicationUIDLabel] != string(app.UID) {
			// A dangling ReplicaSet reference can outlive the set and its
			// labels. Its generated name is only evidence of a possible
			// descendant, never authority to adopt or delete the Pod.
			if owner == nil || owner.Kind != "ReplicaSet" || !strings.HasPrefix(owner.Name, deploymentName+"-") {
				continue
			}
		}
		if rs == nil || !isControllerOwner(owner, appsv1.SchemeGroupVersion.String(), "ReplicaSet", rs.Name, rs.UID) || pod.UID == "" {
			return inventory, conflict(pod, "ControllerMismatch")
		}
		inventory.pods = append(inventory.pods, pod)
		if pod.DeletionTimestamp == nil && pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			count++
		}
	}
	inventory.replicas = &count
	return inventory, nil
}

func (r *ApplicationReconciler) observeDrain(ctx context.Context, app *api.Application, deployment *appsv1.Deployment) (drainObservation, error) {
	inventory, err := r.observeWorkload(ctx, app, deployment)
	if err != nil {
		return drainObservation{}, err
	}
	out := drainObservation{replicas: inventory.replicas, active: len(inventory.pods) > 0}
	if deployment != nil {
		if replicaCount(deployment.Spec.Replicas) != 0 || deployment.Status.Replicas != 0 ||
			deployment.Status.ReadyReplicas != 0 || deployment.Status.AvailableReplicas != 0 || deployment.Status.UpdatedReplicas != 0 ||
			(deployment.Status.TerminatingReplicas != nil && *deployment.Status.TerminatingReplicas != 0) {
			out.active = true
			return out, nil
		}
		if deployment.Status.ObservedGeneration < deployment.Generation {
			return out, nil
		}
	}
	for _, rs := range inventory.sets {
		if replicaCount(rs.Spec.Replicas) != 0 || rs.Status.Replicas != 0 || rs.Status.ReadyReplicas != 0 ||
			rs.Status.AvailableReplicas != 0 || rs.Status.FullyLabeledReplicas != 0 ||
			(rs.Status.TerminatingReplicas != nil && *rs.Status.TerminatingReplicas != 0) {
			out.active = true
			return out, nil
		}
		if rs.Status.ObservedGeneration < rs.Generation {
			return out, nil
		}
		if sameDeploymentTemplate(&rs.Spec.Template, &deployment.Spec.Template) {
			if out.targetObserved {
				return out, conflict(rs, "MultipleTargetReplicaSets")
			}
			out.targetObserved = rs.DeletionTimestamp == nil
		}
	}
	out.complete = !out.active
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
		in.replicas = in.drain.replicas
		return err
	}
	if err != nil {
		return errors.New("cannot verify stopped Deployment")
	}
	in.deploymentUID, in.deploymentGeneration = dep.UID, dep.Generation
	in.drain, err = r.observeDrain(ctx, app, &dep)
	in.replicas = in.drain.replicas
	return err
}
