package controller

import (
	"context"
	"errors"
	"fmt"
	"sort"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type reconciliationError struct{ cause error }

var errInvalidIngressController = errors.New("Traefik HTTPS requires IngressClass controller traefik.io/ingress-controller")

func (e *reconciliationError) Error() string { return "Application reconciliation failed" }
func (e *reconciliationError) Unwrap() error { return e.cause }

// @TODO: Ready does not guarantee application health or HTTP availability without probes.
func (r *Reconciler) recordStatus(ctx context.Context, application *paasv1alpha1.Application, desired *appsv1.Deployment, reconcileErr error) error {
	before := application.DeepCopy()
	updated := application.DeepCopy()
	updated.Status.ObservedGeneration = application.Generation
	condition, observationErr := r.readiness(ctx, application, desired, reconcileErr)
	condition.Type = "Ready"
	condition.ObservedGeneration = application.Generation
	meta.SetStatusCondition(&updated.Status.Conditions, condition)
	if apiequality.Semantic.DeepEqual(before.Status, updated.Status) {
		return observationErr
	}
	if err := r.Status().Patch(ctx, updated, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return errors.Join(observationErr, fmt.Errorf("persist Application Status: %w", err))
	}
	return observationErr
}

func failureCondition(err error) metav1.Condition {
	reason, message := "ReconcileFailed", "Required resources could not be reconciled"
	if errors.Is(err, errInvalidIngressController) {
		message = errInvalidIngressController.Error()
	} else if errors.Is(err, errOwnershipConflict) {
		reason, message = "OwnershipConflict", "A required resource has a different controller owner"
	} else if apierrors.IsForbidden(err) {
		reason, message = "PermissionDenied", "Permissions do not allow a required operation"
	}
	return metav1.Condition{Status: metav1.ConditionFalse, Reason: reason, Message: message}
}

func (r *Reconciler) readiness(ctx context.Context, application *paasv1alpha1.Application, desired *appsv1.Deployment, reconcileErr error) (metav1.Condition, error) {
	progressing := metav1.Condition{Status: metav1.ConditionFalse, Reason: "Progressing", Message: "Waiting for the current execution to become available"}
	if reconcileErr != nil {
		return failureCondition(reconcileErr), nil
	}
	if desired == nil {
		return progressing, nil
	}
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var deployment appsv1.Deployment
	if err := reader.Get(ctx, client.ObjectKeyFromObject(desired), &deployment); err != nil {
		return failureCondition(err), err
	}
	if err := checkOwnership(&deployment, application); err != nil {
		return failureCondition(err), err
	}
	if deployment.UID == "" || deployment.DeletionTimestamp != nil || deployment.Spec.Replicas == nil || *deployment.Spec.Replicas != 1 || deployment.Spec.MinReadySeconds != 10 || !apiequality.Semantic.DeepEqual(deployment.Spec.Selector, desired.Spec.Selector) || !matchesExecutionTemplate(&deployment.Spec.Template, &desired.Spec.Template) {
		return progressing, nil
	}
	var pods corev1.PodList
	if err := reader.List(ctx, &pods, client.InNamespace(application.Namespace), client.MatchingLabels(deployment.Spec.Selector.MatchLabels)); err != nil {
		return failureCondition(err), err
	}
	sort.Slice(pods.Items, func(i, j int) bool { return pods.Items[i].Name < pods.Items[j].Name })
	podUnready := false
	currentPods := 0
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := controllerOwner(pod, "apps", "ReplicaSet")
		if owner == nil || pod.DeletionTimestamp != nil {
			continue
		}
		var replicaSet appsv1.ReplicaSet
		if err := reader.Get(ctx, client.ObjectKey{Namespace: pod.Namespace, Name: owner.Name}, &replicaSet); apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return failureCondition(err), err
		}
		deploymentOwner := controllerOwner(&replicaSet, "apps", "Deployment")
		if replicaSet.UID != owner.UID || deploymentOwner == nil || deploymentOwner.UID != deployment.UID || deploymentOwner.Name != deployment.Name || !matchesReplicaSetTemplate(&replicaSet.Spec.Template, &deployment.Spec.Template) || !matchesExecutionTemplate(&corev1.PodTemplateSpec{ObjectMeta: pod.ObjectMeta, Spec: pod.Spec}, &deployment.Spec.Template) {
			continue
		}
		currentPods++
		readyContainer := false
		for _, state := range pod.Status.ContainerStatuses {
			if state.Name != "application" {
				continue
			}
			if reason := currentContainerFailure(state.State); reason != "" {
				return metav1.Condition{Status: metav1.ConditionFalse, Reason: reason, Message: "The current application container is not ready; Kubernetes continues recovery"}, nil
			}
			readyContainer = state.Ready && state.State.Running != nil
		}
		if pod.Status.Phase != corev1.PodRunning || !readyContainer {
			podUnready = true
		}
	}
	status := deployment.Status
	if currentPods == 0 || podUnready || status.ObservedGeneration < deployment.Generation || status.Replicas != 1 || status.UpdatedReplicas != 1 || status.ReadyReplicas != 1 || status.AvailableReplicas != 1 || (status.TerminatingReplicas != nil && *status.TerminatingReplicas != 0) {
		return progressing, nil
	}
	return metav1.Condition{Status: metav1.ConditionTrue, Reason: "Ready", Message: "Required resources are converged and the current rollout is available"}, nil
}

func matchesReplicaSetTemplate(actual, desired *corev1.PodTemplateSpec) bool {
	actual, desired = actual.DeepCopy(), desired.DeepCopy()
	delete(actual.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
	delete(desired.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
	return apiequality.Semantic.DeepEqual(actual, desired)
}

func matchesExecutionTemplate(actual, desired *corev1.PodTemplateSpec) bool {
	if actual.Spec.RestartPolicy != desired.Spec.RestartPolicy || len(actual.Spec.Containers) != 1 || len(desired.Spec.Containers) != 1 {
		return false
	}
	for key, value := range desired.Labels {
		if key != "pod-template-hash" && actual.Labels[key] != value {
			return false
		}
	}
	if !matchesManagedAnnotations(actual.Annotations, desired.Annotations) {
		return false
	}
	got, want := actual.Spec.Containers[0], desired.Spec.Containers[0]
	if got.Name != want.Name || got.Image != want.Image || !apiequality.Semantic.DeepEqual(got.Env, want.Env) || !apiequality.Semantic.DeepEqual(got.EnvFrom, want.EnvFrom) || !apiequality.Semantic.DeepEqual(got.Ports, want.Ports) {
		return false
	}
	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		request, limit := got.Resources.Requests[name], got.Resources.Limits[name]
		if request.Cmp(want.Resources.Requests[name]) != 0 || limit.Cmp(want.Resources.Limits[name]) != 0 {
			return false
		}
	}
	return true
}

func matchesManagedAnnotations(actual, desired map[string]string) bool {
	for _, key := range []string{envGenerationAnnotation, configMapVersionAnnotation, secretVersionAnnotation, baseVersionAnnotation} {
		got, gotPresent := actual[key]
		want, wantPresent := desired[key]
		if gotPresent != wantPresent || got != want {
			return false
		}
	}
	return true
}

func controllerOwner(object metav1.Object, group, kind string) *metav1.OwnerReference {
	owner := metav1.GetControllerOf(object)
	if owner == nil || owner.Kind != kind || owner.UID == "" || owner.Name == "" {
		return nil
	}
	version, err := schema.ParseGroupVersion(owner.APIVersion)
	if err != nil || version.Group != group || version.Version == "" {
		return nil
	}
	return owner
}

func currentContainerFailure(state corev1.ContainerState) string {
	if state.Waiting != nil {
		switch state.Waiting.Reason {
		case "ErrImagePull", "ImagePullBackOff":
			return "ImagePullFailed"
		case "CreateContainerConfigError", "CreateContainerError":
			return "ContainerPreparationFailed"
		case "CrashLoopBackOff":
			return "CrashLoopBackOff"
		}
	}
	if state.Terminated != nil {
		if state.Terminated.Reason == "OOMKilled" {
			return "OOMKilled"
		}
		return "ProcessExited"
	}
	return ""
}

func (r *Reconciler) mapPod(ctx context.Context, pod client.Object) []ctrl.Request {
	owner := controllerOwner(pod, "apps", "ReplicaSet")
	if owner == nil {
		return nil
	}
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var replicaSet appsv1.ReplicaSet
	if err := reader.Get(ctx, client.ObjectKey{Namespace: pod.GetNamespace(), Name: owner.Name}, &replicaSet); err != nil || replicaSet.UID != owner.UID || !matchesManagedAnnotations(pod.GetAnnotations(), replicaSet.Spec.Template.Annotations) {
		return nil
	}
	return r.mapReplicaSet(ctx, &replicaSet)
}

func (r *Reconciler) mapReplicaSet(ctx context.Context, object client.Object) []ctrl.Request {
	owner := controllerOwner(object, "apps", "Deployment")
	if owner == nil {
		return nil
	}
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var deployment appsv1.Deployment
	if err := reader.Get(ctx, client.ObjectKey{Namespace: object.GetNamespace(), Name: owner.Name}, &deployment); err != nil || deployment.UID != owner.UID {
		return nil
	}
	var replicaSet appsv1.ReplicaSet
	err := reader.Get(ctx, client.ObjectKeyFromObject(object), &replicaSet)
	if err == nil {
		if replicaSet.UID != object.GetUID() || !matchesReplicaSetTemplate(&replicaSet.Spec.Template, &deployment.Spec.Template) {
			return nil
		}
	} else if !apierrors.IsNotFound(err) {
		return nil
	}
	applicationOwner := controllerOwner(&deployment, paasv1alpha1.GroupVersion.Group, "Application")
	if applicationOwner == nil {
		return nil
	}
	var application paasv1alpha1.Application
	if err := reader.Get(ctx, client.ObjectKey{Namespace: deployment.Namespace, Name: applicationOwner.Name}, &application); err != nil || application.DeletionTimestamp != nil || checkOwnership(&deployment, &application) != nil {
		return nil
	}
	return []ctrl.Request{{NamespacedName: client.ObjectKeyFromObject(&application)}}
}
