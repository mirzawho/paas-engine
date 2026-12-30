package controller

import (
	"errors"
	"fmt"

	reference "github.com/distribution/reference"
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/validation"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func desiredDeployment(app *api.Application) (*appsv1.Deployment, error) {
	// Stored objects may predate admission. Revalidate the live execution
	// contract before constructing a mutation, without logging submitted values.
	resources, problems := validation.ApplicationResources(app.Spec)
	if len(problems) != 0 {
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
	labels := SelectorLabels(app)
	replicas, deadline, history := replicaCount(app.Spec.Replicas), int32(600), int32(3)
	grace, automount := int64(30), false
	surge, unavailable := intstr.FromInt32(1), intstr.FromInt32(0)
	container := corev1.Container{Name: "app", Image: app.Spec.Image, ImagePullPolicy: policy, Resources: resources}
	container.SecurityContext = &corev1.SecurityContext{Privileged: &automount, AllowPrivilegeEscalation: &automount, SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}}
	if app.Spec.Port != nil {
		container.Ports = []corev1.ContainerPort{{Name: ContainerPortName, ContainerPort: *app.Spec.Port, Protocol: corev1.ProtocolTCP}}
	}
	if app.Spec.Probe != nil {
		makeProbe := func(p *api.HTTPPathProbe, failures int32) *corev1.Probe {
			if p == nil {
				return nil
			}
			return &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: p.Path, Port: intstr.FromString(ContainerPortName), Scheme: corev1.URISchemeHTTP}}, TimeoutSeconds: 2, PeriodSeconds: 5, SuccessThreshold: 1, FailureThreshold: failures}
		}
		container.StartupProbe = makeProbe(app.Spec.Probe.Startup, 60)
		container.ReadinessProbe = makeProbe(app.Spec.Probe.Readiness, 3)
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas, Selector: &metav1.LabelSelector{MatchLabels: labels},
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{MaxSurge: &surge, MaxUnavailable: &unavailable}},
			MinReadySeconds: 10, ProgressDeadlineSeconds: &deadline, RevisionHistoryLimit: &history,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: SelectorLabels(app)},
				Spec: corev1.PodSpec{AutomountServiceAccountToken: &automount, TerminationGracePeriodSeconds: &grace,
					Containers: []corev1.Container{container}},
			},
		},
	}, nil
}

// projectDeploymentSpec applies the fields managed by the baseline controller.
// Keep observation on this same projection so API defaults and unrelated
// metadata do not look like drift.
func projectDeploymentSpec(current, desired *appsv1.Deployment) {
	current.Spec.Replicas = desired.Spec.Replicas
	current.Spec.Strategy = desired.Spec.Strategy
	current.Spec.MinReadySeconds = desired.Spec.MinReadySeconds
	current.Spec.ProgressDeadlineSeconds = desired.Spec.ProgressDeadlineSeconds
	current.Spec.RevisionHistoryLimit = desired.Spec.RevisionHistoryLimit
	if current.Spec.Template.Labels == nil {
		current.Spec.Template.Labels = map[string]string{}
	}
	for k, v := range desired.Spec.Template.Labels {
		current.Spec.Template.Labels[k] = v
	}
	current.Spec.Template.Spec.HostNetwork = false
	current.Spec.Template.Spec.HostPID = false
	current.Spec.Template.Spec.HostIPC = false
	current.Spec.Template.Spec.ServiceAccountName = desired.Spec.Template.Spec.ServiceAccountName
	current.Spec.Template.Spec.DeprecatedServiceAccount = desired.Spec.Template.Spec.DeprecatedServiceAccount
	current.Spec.Template.Spec.AutomountServiceAccountToken = desired.Spec.Template.Spec.AutomountServiceAccountToken
	current.Spec.Template.Spec.TerminationGracePeriodSeconds = desired.Spec.Template.Spec.TerminationGracePeriodSeconds
	// Preserve API defaults while projecting the managed container fields.
	if len(current.Spec.Template.Spec.Containers) != 1 || current.Spec.Template.Spec.Containers[0].Name != "app" {
		current.Spec.Template.Spec.Containers = desired.Spec.Template.Spec.Containers
		return
	}
	c, want := &current.Spec.Template.Spec.Containers[0], desired.Spec.Template.Spec.Containers[0]
	c.Image, c.ImagePullPolicy, c.Ports = want.Image, want.ImagePullPolicy, want.Ports
	if c.SecurityContext == nil {
		c.SecurityContext = &corev1.SecurityContext{}
	}
	c.SecurityContext.Privileged = want.SecurityContext.Privileged
	c.SecurityContext.AllowPrivilegeEscalation = want.SecurityContext.AllowPrivilegeEscalation
	c.SecurityContext.SeccompProfile = want.SecurityContext.SeccompProfile
	c.StartupProbe, c.ReadinessProbe = want.StartupProbe, want.ReadinessProbe
	if c.Resources.Requests == nil {
		c.Resources.Requests = corev1.ResourceList{}
	}
	if c.Resources.Limits == nil {
		c.Resources.Limits = corev1.ResourceList{}
	}
	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		c.Resources.Requests[name] = want.Resources.Requests[name]
		c.Resources.Limits[name] = want.Resources.Limits[name]
	}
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
