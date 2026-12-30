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
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	readyConditionType   = "Ready"
	stoppedConditionType = "Stopped"
	readyReason          = "Ready"
	progressingReason    = "Progressing"
	ownershipReason      = "OwnershipConflict"
	applyFailureReason   = "ApplyFailed"
	dependencyReason     = "DependencyFailed"
	podTemplateHash      = appsv1.DefaultDeploymentUniqueLabelKey
)

type assessmentInput struct {
	applicationNamespace  string
	applicationName       string
	applicationUID        types.UID
	applicationGeneration int64

	controlPresent    bool
	controlValid      bool
	controlUID        types.UID
	controlGeneration int64
	controlIntent     api.Intent
	controlUnreadable bool
	drain             drainObservation
	drainFailure      string

	desiredReplicas int32

	deploymentName               string
	deploymentPresent            bool
	deploymentOwned              bool
	deploymentUID                types.UID
	deploymentGeneration         int64
	deploymentObservedGeneration int64
	deploymentReplicas           int32
	updatedReplicas              int32
	readyReplicas                int32
	availableReplicas            int32
	deploymentConditions         []appsv1.DeploymentCondition
	deploymentSpecMatches        bool
	rolloutComplete              bool
	workloadObstacle             string

	serviceRequired   bool
	serviceConverged  bool
	readinessProbeSet bool

	failureReason string
}

type assessmentResult struct {
	input     assessmentInput
	condition metav1.Condition
	stopped   metav1.Condition
}

func assessApplicationReady(in assessmentInput) assessmentResult {
	status := metav1.ConditionFalse
	reason := progressingReason
	var message string

	switch {
	case in.controlUnreadable:
		reason = dependencyReason
		message = "The protected control could not be read. Verify access before activating or scaling this workload."
	case !in.controlPresent:
		message = fmt.Sprintf("Application %s/%s is waiting for its protected control; verify provisioning and the Application UID binding.", in.applicationNamespace, in.applicationName)
	case !in.controlValid:
		reason = ownershipReason
		message = fmt.Sprintf("Application %s/%s has no valid current control binding; verify the protected control identity and intent.", in.applicationNamespace, in.applicationName)
	case in.controlIntent != api.IntentRunning:
		message = fmt.Sprintf("Application %s/%s is not ready because the current control does not request running intent.", in.applicationNamespace, in.applicationName)
		if in.failureReason != "" {
			reason = in.failureReason
			message = "A managed resource could not be reconciled. Check the owned Deployment and Service separately from termination."
		}
	case in.failureReason != "":
		reason = in.failureReason
		message = fmt.Sprintf("Application %s/%s could not reconcile its current workload; inspect the owned Deployment and required Service.", in.applicationNamespace, in.applicationName)
	case !in.deploymentPresent:
		message = fmt.Sprintf("Deployment %s/%s is not present yet; inspect reconciliation and the current Application control.", in.applicationNamespace, in.deploymentName)
	case !in.deploymentOwned:
		reason = ownershipReason
		message = fmt.Sprintf("Deployment %s/%s has a conflicting controller owner; inspect its owner reference before retrying.", in.applicationNamespace, in.deploymentName)
	case !in.deploymentSpecMatches:
		message = fmt.Sprintf("Deployment %s/%s does not match the current Application target; inspect its spec and reconcile again.", in.applicationNamespace, in.deploymentName)
	case in.deploymentObservedGeneration < in.deploymentGeneration:
		message = fmt.Sprintf("Deployment %s/%s has not observed its current generation; inspect rollout progress and Pod events.", in.applicationNamespace, in.deploymentName)
	case in.workloadObstacle != "":
		reason = in.workloadObstacle
		message = "The current target is blocked. Inspect its Pod events, image availability and scheduling constraints."
	case deploymentDeadlineExceeded(in.deploymentConditions):
		reason = applyFailureReason
		message = fmt.Sprintf("Deployment %s/%s reported a stalled rollout; inspect current Pod events and placement constraints.", in.applicationNamespace, in.deploymentName)
	case in.serviceRequired && !in.serviceConverged:
		reason = dependencyReason
		message = fmt.Sprintf("Service for Application %s/%s has not converged; inspect the owned Service identity and spec.", in.applicationNamespace, in.applicationName)
	case !in.rolloutComplete || in.deploymentReplicas != in.desiredReplicas || in.updatedReplicas != in.desiredReplicas || in.readyReplicas != in.desiredReplicas || in.availableReplicas != in.desiredReplicas:
		message = fmt.Sprintf("Deployment %s/%s has not completed the current rollout; inspect updated, ready, available, and old ReplicaSet Pods.", in.applicationNamespace, in.deploymentName)
	default:
		status = metav1.ConditionTrue
		reason = readyReason
		message = fmt.Sprintf("Deployment %s/%s and required baseline resources have converged for Application %s/%s.", in.applicationNamespace, in.deploymentName, in.applicationNamespace, in.applicationName)
		if !in.readinessProbeSet {
			message += " Pod readiness does not verify HTTP application health because no readiness probe is configured."
		}
	}

	return assessmentResult{input: in, stopped: assessStopped(in, status), condition: metav1.Condition{
		Type: readyConditionType, Status: status, Reason: reason, Message: boundedConditionMessage(message),
		ObservedGeneration: in.applicationGeneration,
	}}
}

// Stopped is independent of routing and readiness. A newer running command
// invalidates a prior stop even when the Application generation is unchanged.
func assessStopped(in assessmentInput, ready metav1.ConditionStatus) metav1.Condition {
	condition := metav1.Condition{Type: stoppedConditionType, ObservedGeneration: in.applicationGeneration,
		Status: metav1.ConditionUnknown, Reason: "ControlUnavailable", Message: "Verify the current protected control before confirming termination."}
	switch {
	case !in.controlValid:
		return condition
	case in.controlIntent == api.IntentRunning:
		condition.Status, condition.Reason = metav1.ConditionFalse, "Starting"
		condition.Message = "Running intent is current. Awaiting the requested workload."
		if ready == metav1.ConditionTrue || in.availableReplicas > 0 {
			condition.Reason = "Running"
			condition.Message = "Running intent is current and workload capacity is available."
		}
	case in.drainFailure != "":
		condition.Reason = in.drainFailure
		condition.Message = "Termination is unconfirmed. Verify ownership and the current Deployment, ReplicaSets and Pods."
	case in.drain.complete:
		condition.Status, condition.Reason = metav1.ConditionTrue, "Stopped"
		condition.Message = "The current stop is confirmed by Kubernetes. No owned Pods remain."
	default:
		condition.Reason = "Stopping"
		condition.Message = "Waiting for zero observed replicas and termination of all owned Pods."
		if in.drain.active {
			condition.Status = metav1.ConditionFalse
		}
	}
	return condition
}

func boundedConditionMessage(message string) string {
	const maxMessageRunes = 512
	runes := []rune(message)
	if len(runes) > maxMessageRunes {
		return string(runes[:maxMessageRunes])
	}
	return message
}

func deploymentDeadlineExceeded(conditions []appsv1.DeploymentCondition) bool {
	for _, condition := range conditions {
		if condition.Type == appsv1.DeploymentProgressing && condition.Status == corev1.ConditionFalse && condition.Reason == "ProgressDeadlineExceeded" {
			return true
		}
	}
	return false
}

func (r *ApplicationReconciler) observeApplication(ctx context.Context, app *api.Application, control *api.ApplicationControl, controlPresent, controlValid bool, operationErr error) (ctrl.Result, error) {
	in := assessmentInput{
		applicationNamespace: app.Namespace, applicationName: app.Name, applicationUID: app.UID,
		applicationGeneration: app.Generation, controlPresent: controlPresent, controlValid: controlValid,
	}
	if controlPresent && control != nil {
		in.controlUID = control.UID
		in.controlGeneration = control.Generation
		in.controlIntent = control.Spec.Intent
	}
	in.desiredReplicas = replicaCount(app.Spec.Replicas)
	in.controlUnreadable = !controlPresent && operationErr != nil
	in.readinessProbeSet = app.Spec.Probe != nil && app.Spec.Probe.Readiness != nil

	if operationErr != nil {
		in.failureReason = statusFailureReason(operationErr)
	}
	if controlValid && control.Spec.Intent == api.IntentStopped {
		if err := r.observeStoppedTarget(ctx, app, &in); err != nil {
			in.drainFailure = statusFailureReason(err)
			if operationErr == nil {
				operationErr = err
			}
		}
	} else if controlValid && operationErr == nil {
		if err := r.observeRunningTarget(ctx, app, &in); err != nil {
			if errors.Is(err, errTargetChanged) {
				return ctrl.Result{RequeueAfter: time.Second}, nil
			}
			in.failureReason = statusFailureReason(err)
		}
	}

	result := assessApplicationReady(in)
	if err := r.writeAssessment(ctx, result); errors.Is(err, errTargetChanged) {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	} else if err != nil {
		return ctrl.Result{}, err
	}
	if operationErr != nil {
		return ctrl.Result{}, operationErr
	}
	// A Pod can disappear after the last Deployment event. While a drain or
	// start is pending, recheck descendants even if no watch event arrives.
	if controlValid && result.stopped.Status != metav1.ConditionTrue && result.condition.Status != metav1.ConditionTrue {
		return ctrl.Result{RequeueAfter: 2 * time.Second}, nil
	}
	return ctrl.Result{}, nil
}

func statusFailureReason(err error) string {
	var conflictErr *OwnershipConflict
	if errors.As(err, &conflictErr) {
		return ownershipReason
	}
	var svcErr *serviceError
	if errors.As(err, &svcErr) {
		return dependencyReason
	}
	return applyFailureReason
}

func (r *ApplicationReconciler) observeRunningTarget(ctx context.Context, app *api.Application, in *assessmentInput) error {
	desired, err := desiredDeployment(app)
	if err != nil {
		return err
	}
	in.desiredReplicas = replicaCount(desired.Spec.Replicas)
	in.deploymentPresent = false
	in.deploymentName = desired.Name
	in.serviceRequired = app.Spec.Port != nil
	var deployment appsv1.Deployment
	if err := r.Reader.Get(ctx, client.ObjectKeyFromObject(desired), &deployment); apierrors.IsNotFound(err) {
		in.serviceConverged, err = r.observeService(ctx, app)
		return err
	} else if err != nil {
		return fmt.Errorf("read current Deployment: %w", err)
	}
	if deployment.DeletionTimestamp != nil {
		return errDeletingDeployment
	}
	if deployment.UID == "" {
		return errTargetChanged
	}
	in.deploymentPresent = true
	in.deploymentUID = deployment.UID
	in.deploymentGeneration = deployment.Generation
	in.deploymentObservedGeneration = deployment.Status.ObservedGeneration
	in.deploymentReplicas = deployment.Status.Replicas
	in.updatedReplicas = deployment.Status.UpdatedReplicas
	in.readyReplicas = deployment.Status.ReadyReplicas
	in.availableReplicas = deployment.Status.AvailableReplicas
	in.deploymentConditions = append([]appsv1.DeploymentCondition(nil), deployment.Status.Conditions...)
	if err := VerifyOwned(&deployment, app); err != nil {
		return err
	}
	in.deploymentOwned = true
	if err := verifyWorkloadProfile(&deployment); err != nil {
		return err
	}
	in.deploymentSpecMatches = matchesDeploymentTarget(&deployment, desired)

	in.rolloutComplete = false
	in.workloadObstacle = ""
	if in.deploymentSpecMatches && in.deploymentObservedGeneration >= in.deploymentGeneration {
		in.rolloutComplete, in.workloadObstacle, err = r.observeDeploymentRollout(ctx, app, &deployment, in.desiredReplicas)
	}
	if err != nil {
		return err
	}
	in.serviceConverged, err = r.observeService(ctx, app)
	return err
}

// Compare the entire execution spec, including fields the projection does not
// mutate. Only the API server defaults observed on baseline Deployments are
// equivalent to omitted fields. The builder owns the remaining fields.
func matchesDeploymentTarget(live, desired *appsv1.Deployment) bool {
	spec := live.Spec.DeepCopy()
	pod := &spec.Template.Spec
	if pod.RestartPolicy == corev1.RestartPolicyAlways {
		pod.RestartPolicy = ""
	}
	if pod.DNSPolicy == corev1.DNSClusterFirst {
		pod.DNSPolicy = ""
	}
	if pod.SchedulerName == corev1.DefaultSchedulerName {
		pod.SchedulerName = ""
	}
	if pod.SecurityContext != nil && equality.Semantic.DeepEqual(*pod.SecurityContext, corev1.PodSecurityContext{}) {
		pod.SecurityContext = nil
	}
	for i := range pod.Containers {
		c := &pod.Containers[i]
		if c.TerminationMessagePath == corev1.TerminationMessagePathDefault {
			c.TerminationMessagePath = ""
		}
		if c.TerminationMessagePolicy == corev1.TerminationMessageReadFile {
			c.TerminationMessagePolicy = ""
		}
	}
	return equality.Semantic.DeepEqual(*spec, desired.Spec)
}

func (r *ApplicationReconciler) observeService(ctx context.Context, app *api.Application) (bool, error) {
	desired, err := desiredService(app)
	if err != nil {
		return false, err
	}
	name, err := ResourceName(app.Name, "service")
	if err != nil {
		return false, err
	}
	var current corev1.Service
	err = r.Reader.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &current)
	if apierrors.IsNotFound(err) {
		return desired == nil, nil
	}
	if err != nil {
		return false, serviceFailure("ReadFailed", err)
	}
	if err := VerifyOwned(&current, app); err != nil {
		return false, err
	}
	if desired == nil || current.DeletionTimestamp != nil {
		return false, nil
	}
	projected := current.DeepCopy()
	projectService(projected, desired)
	return equality.Semantic.DeepEqual(projected.Spec.Type, current.Spec.Type) &&
		equality.Semantic.DeepEqual(projected.Spec.Selector, current.Spec.Selector) &&
		equality.Semantic.DeepEqual(projected.Spec.Ports, current.Spec.Ports), nil
}

func (r *ApplicationReconciler) observeDeploymentRollout(ctx context.Context, app *api.Application, deployment *appsv1.Deployment, desiredReplicas int32) (bool, string, error) {
	if deployment.Spec.Selector == nil {
		return false, "", conflict(deployment, "SelectorMissing")
	}
	selector, err := metav1.LabelSelectorAsSelector(deployment.Spec.Selector)
	if err != nil || selector == nil || selector.Empty() {
		return false, "", conflict(deployment, "SelectorInvalid")
	}
	var replicaSets appsv1.ReplicaSetList
	if err := r.Reader.List(ctx, &replicaSets, client.InNamespace(app.Namespace), client.MatchingLabelsSelector{Selector: selector}); err != nil {
		return false, "", fmt.Errorf("list current ReplicaSets: %w", err)
	}
	owned := make(map[types.UID]*appsv1.ReplicaSet, len(replicaSets.Items))
	var target *appsv1.ReplicaSet
	complete := true
	for i := range replicaSets.Items {
		replicaSet := &replicaSets.Items[i]
		owner := metav1.GetControllerOf(replicaSet)
		if !isControllerOwner(owner, appsv1.SchemeGroupVersion.String(), "Deployment", deployment.Name, deployment.UID) {
			return false, "", conflict(replicaSet, "ControllerMismatch")
		}
		if replicaSet.UID == "" {
			return false, "", conflict(replicaSet, "MissingIdentity")
		}
		owned[replicaSet.UID] = replicaSet
		if sameDeploymentTemplate(&replicaSet.Spec.Template, &deployment.Spec.Template) {
			if target != nil {
				return false, "", conflict(replicaSet, "MultipleTargetReplicaSets")
			}
			target = replicaSet
		} else if replicaCount(replicaSet.Spec.Replicas) != 0 || replicaSet.Status.Replicas != 0 || replicaSet.Status.ReadyReplicas != 0 || replicaSet.Status.AvailableReplicas != 0 {
			complete = false
		}
	}
	if target == nil || target.DeletionTimestamp != nil {
		return false, "", nil
	}
	complete = complete && replicaCount(target.Spec.Replicas) == desiredReplicas && target.Status.ObservedGeneration >= target.Generation &&
		target.Status.Replicas == desiredReplicas && target.Status.ReadyReplicas == desiredReplicas && target.Status.AvailableReplicas == desiredReplicas
	var pods corev1.PodList
	if err := r.Reader.List(ctx, &pods, client.InNamespace(app.Namespace), client.MatchingLabelsSelector{Selector: selector}); err != nil {
		return false, "", fmt.Errorf("list current workload Pods: %w", err)
	}
	targetPods := int32(0)
	obstacle := ""
	for i := range pods.Items {
		pod := &pods.Items[i]
		// Retained terminal Pods count toward neither the active rollout
		// nor the current target's ready replicas.
		if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			continue
		}
		owner := metav1.GetControllerOf(pod)
		if owner == nil || owner.Kind != "ReplicaSet" || owner.APIVersion != appsv1.SchemeGroupVersion.String() {
			return false, "", conflict(pod, "ControllerMismatch")
		}
		replicaSet := owned[owner.UID]
		if replicaSet == nil || replicaSet.Name != owner.Name {
			return false, "", conflict(pod, "ControllerMismatch")
		}
		// An old Pod still terminating is outside the Deployment's active
		// count. A terminating target cannot contribute to availability.
		if pod.DeletionTimestamp != nil && replicaSet.UID != target.UID {
			continue
		}
		if replicaSet.UID != target.UID || pod.DeletionTimestamp != nil {
			complete = false
			continue
		}
		if !podReady(pod) {
			complete = false
			if cause := pendingPodReason(pod); cause != "" {
				obstacle = cause
			}
			continue
		}
		targetPods++
	}
	return complete && targetPods == desiredReplicas, obstacle, nil
}

func pendingPodReason(pod *corev1.Pod) string {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse && condition.Reason == "Unschedulable" {
			return "Unschedulable"
		}
	}
	for _, container := range pod.Status.ContainerStatuses {
		if waiting := container.State.Waiting; waiting != nil {
			switch waiting.Reason {
			case "ErrImagePull", "ImagePullBackOff", "InvalidImageName":
				return "ImagePullFailed"
			case "CrashLoopBackOff":
				return "CrashLoopBackOff"
			}
		}
	}
	return ""
}

func isControllerOwner(owner *metav1.OwnerReference, apiVersion, kind, name string, uid types.UID) bool {
	return owner != nil && owner.APIVersion == apiVersion && owner.Kind == kind && owner.Name == name && owner.UID == uid && owner.Controller != nil && *owner.Controller
}

func sameDeploymentTemplate(replicaSet, deployment *corev1.PodTemplateSpec) bool {
	left, right := replicaSet.DeepCopy(), deployment.DeepCopy()
	delete(left.Labels, podTemplateHash)
	delete(right.Labels, podTemplateHash)
	return equality.Semantic.DeepEqual(left, right)
}

func replicaCount(replicas *int32) int32 {
	if replicas == nil {
		return 1
	}
	return *replicas
}

func podReady(pod *corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}

func (r *ApplicationReconciler) writeAssessment(ctx context.Context, result assessmentResult) error {
	var statusBeforeConflict *api.ApplicationStatus
	for attempt := 0; attempt < 4; attempt++ {
		var current api.Application
		key := client.ObjectKey{Namespace: result.input.applicationNamespace, Name: result.input.applicationName}
		if err := r.Reader.Get(ctx, key, &current); apierrors.IsNotFound(err) {
			return errTargetChanged
		} else if err != nil {
			return fmt.Errorf("read Application before status patch: %w", err)
		}
		if current.UID != result.input.applicationUID || current.Generation != result.input.applicationGeneration || current.DeletionTimestamp != nil {
			return errTargetChanged
		}
		if statusBeforeConflict != nil && !equality.Semantic.DeepEqual(*statusBeforeConflict, current.Status) {
			return errTargetChanged
		}
		if err := r.assessmentControlCurrent(ctx, &current, result.input); err != nil {
			return err
		}
		base := current.DeepCopy()
		current.Status.ObservedGeneration = result.input.applicationGeneration
		current.Status.ObservedControl = nil
		if result.input.controlPresent && result.input.controlValid {
			current.Status.ObservedControl = &api.ControlObservation{UID: result.input.controlUID, Generation: result.input.controlGeneration}
		}
		apiMeta.SetStatusCondition(&current.Status.Conditions, result.condition)
		apiMeta.SetStatusCondition(&current.Status.Conditions, result.stopped)
		if equality.Semantic.DeepEqual(base.Status, current.Status) {
			return nil
		}
		if result.condition.Status == metav1.ConditionTrue || result.stopped.Status == metav1.ConditionTrue {
			if err := r.completionEvidenceCurrent(ctx, &current, result); err != nil {
				return err
			}
			if err := r.assessmentControlCurrent(ctx, &current, result.input); err != nil {
				return err
			}
		}
		if err := r.Client.Status().Patch(ctx, &current, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); apierrors.IsConflict(err) {
			statusSnapshot := base.Status
			statusBeforeConflict = &statusSnapshot
			continue
		} else if apierrors.IsNotFound(err) {
			return errTargetChanged
		} else if err != nil {
			return fmt.Errorf("patch Application status: %w", err)
		}
		if err := r.assessmentStillCurrent(ctx, result); err != nil {
			return err
		}
		ctrl.LoggerFrom(ctx).Info("application status observed", "namespace", current.Namespace, "application", current.Name,
			"applicationUID", current.UID, "generation", current.Generation,
			"controlUID", result.input.controlUID, "controlGeneration", result.input.controlGeneration,
			"deploymentUID", result.input.deploymentUID, "deploymentGeneration", result.input.deploymentGeneration,
			"ready", result.condition.Status, "reason", result.condition.Reason,
			"stopped", result.stopped.Status, "lifecycle", result.stopped.Reason)
		return nil
	}
	return errors.New("application status update retries exhausted")
}

func (r *ApplicationReconciler) assessmentStillCurrent(ctx context.Context, result assessmentResult) error {
	var current api.Application
	key := client.ObjectKey{Namespace: result.input.applicationNamespace, Name: result.input.applicationName}
	if err := r.Reader.Get(ctx, key, &current); err != nil {
		return errTargetChanged
	}
	if current.UID != result.input.applicationUID || current.Generation != result.input.applicationGeneration || current.DeletionTimestamp != nil {
		return errTargetChanged
	}
	if err := r.assessmentControlCurrent(ctx, &current, result.input); err != nil {
		return err
	}
	return r.completionEvidenceCurrent(ctx, &current, result)
}

func (r *ApplicationReconciler) completionEvidenceCurrent(ctx context.Context, app *api.Application, result assessmentResult) error {
	if result.stopped.Status == metav1.ConditionTrue {
		var current assessmentInput
		if err := r.observeStoppedTarget(ctx, app, &current); err != nil {
			return err
		}
		if !current.drain.complete || current.deploymentUID != result.input.deploymentUID || current.deploymentGeneration != result.input.deploymentGeneration {
			return errTargetChanged
		}
	}
	if result.condition.Status == metav1.ConditionTrue {
		return r.readyEvidenceCurrent(ctx, app, result.input)
	}
	return nil
}

// Use the same assessment on the final read as on the initial observation.
// Never let healthy counters on a replacement Deployment certify the old one.
func (r *ApplicationReconciler) readyEvidenceCurrent(ctx context.Context, app *api.Application, in assessmentInput) error {
	current := in
	if err := r.observeRunningTarget(ctx, app, &current); err != nil {
		return err
	}
	if current.deploymentUID != in.deploymentUID || current.deploymentGeneration != in.deploymentGeneration || assessApplicationReady(current).condition.Status != metav1.ConditionTrue {
		return errTargetChanged
	}
	return nil
}

func (r *ApplicationReconciler) assessmentControlCurrent(ctx context.Context, app *api.Application, in assessmentInput) error {
	var control api.ApplicationControl
	err := r.Reader.Get(ctx, client.ObjectKey{Namespace: api.SystemNamespace, Name: api.ControlName(app.UID)}, &control)
	if in.controlUnreadable {
		if err != nil && !apierrors.IsNotFound(err) {
			return nil
		}
		return errTargetChanged
	}
	if !in.controlPresent {
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("verify missing Application control: %w", err)
		}
		return errTargetChanged
	}
	if apierrors.IsNotFound(err) {
		return errTargetChanged
	}
	if err != nil {
		return fmt.Errorf("verify current Application control: %w", err)
	}
	if control.UID != in.controlUID || control.Generation != in.controlGeneration {
		return errTargetChanged
	}
	currentValid := VerifyControl(&control, app) == nil && (control.Spec.Intent == api.IntentRunning || control.Spec.Intent == api.IntentStopped) && control.DeletionTimestamp == nil
	if currentValid != in.controlValid || control.Spec.Intent != in.controlIntent {
		return errTargetChanged
	}
	return nil
}
