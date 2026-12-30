package controller

import (
	"errors"
	"fmt"

	reference "github.com/distribution/reference"
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/validation"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func desiredDeployment(app *api.Application) (*appsv1.Deployment, error) {
	// Stored objects may predate admission. Revalidate the live execution
	// contract before constructing a mutation, without logging submitted values.
	if problems := validation.Application(app.Spec); len(problems) != 0 {
		return nil, fmt.Errorf("stored Application failed validation: %s", problems[0].Field)
	}
	name, err := ResourceName(app.Name, "deployment")
	if err != nil {
		return nil, err
	}
	ref, err := reference.ParseNormalizedNamed(app.Spec.Image)
	if err != nil {
		return nil, errors.New("invalid image reference")
	}
	policy := corev1.PullAlways
	if _, ok := ref.(reference.Digested); ok {
		policy = corev1.PullIfNotPresent
	} else if tagged, ok := ref.(reference.Tagged); ok && tagged.Tag() != "latest" {
		policy = corev1.PullIfNotPresent
	}
	parse := func(value string) (resource.Quantity, error) { return resource.ParseQuantity(value) }
	rc, err := parse(app.Spec.Resources.Requests.CPU)
	if err != nil {
		return nil, fmt.Errorf("invalid cpu request: %w", err)
	}
	rm, err := parse(app.Spec.Resources.Requests.Memory)
	if err != nil {
		return nil, fmt.Errorf("invalid memory request: %w", err)
	}
	lc, err := parse(app.Spec.Resources.Limits.CPU)
	if err != nil {
		return nil, fmt.Errorf("invalid cpu limit: %w", err)
	}
	lm, err := parse(app.Spec.Resources.Limits.Memory)
	if err != nil {
		return nil, fmt.Errorf("invalid memory limit: %w", err)
	}
	labels := SelectorLabels(app)
	one, deadline, history := int32(1), int32(600), int32(3)
	grace, automount := int64(30), false
	surge, unavailable := intstr.FromInt32(1), intstr.FromInt32(0)
	container := corev1.Container{Name: "app", Image: app.Spec.Image, ImagePullPolicy: policy, Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: rc, corev1.ResourceMemory: rm}, Limits: corev1.ResourceList{corev1.ResourceCPU: lc, corev1.ResourceMemory: lm}}}
	container.SecurityContext = &corev1.SecurityContext{Privileged: &automount, AllowPrivilegeEscalation: &automount, SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}}
	if app.Spec.Port != nil {
		container.Ports = []corev1.ContainerPort{{Name: ContainerPortName, ContainerPort: *app.Spec.Port, Protocol: corev1.ProtocolTCP}}
	}
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace}, Spec: appsv1.DeploymentSpec{Replicas: &one, Selector: &metav1.LabelSelector{MatchLabels: labels}, Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType, RollingUpdate: &appsv1.RollingUpdateDeployment{MaxSurge: &surge, MaxUnavailable: &unavailable}}, MinReadySeconds: 10, ProgressDeadlineSeconds: &deadline, RevisionHistoryLimit: &history, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: SelectorLabels(app)}, Spec: corev1.PodSpec{AutomountServiceAccountToken: &automount, TerminationGracePeriodSeconds: &grace, Containers: []corev1.Container{container}}}}}, nil
}

// These additions are outside the fixed baseline. Reject an incompatible
// live template rather than silently accepting a new execution boundary.
func verifyWorkloadProfile(deployment *appsv1.Deployment) error {
	pod := &deployment.Spec.Template.Spec
	if len(pod.Volumes) != 0 || len(pod.InitContainers) != 0 || len(pod.EphemeralContainers) != 0 || len(pod.Containers) != 1 || pod.Containers[0].Name != "app" {
		return conflict(deployment, "UnsupportedWorkloadProfile")
	}
	c := &pod.Containers[0]
	if len(c.VolumeMounts) != 0 || len(c.VolumeDevices) != 0 || c.SecurityContext != nil && c.SecurityContext.Capabilities != nil && len(c.SecurityContext.Capabilities.Add) != 0 {
		return conflict(deployment, "UnsupportedWorkloadProfile")
	}
	return nil
}
