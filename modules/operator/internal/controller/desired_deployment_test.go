package controller

import (
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"testing"
)

func TestDesiredDeployment(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "test-uid"}, Spec: api.ApplicationSpec{Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "500m", Memory: "128Mi"}}}}
	for _, tc := range []struct {
		image  string
		policy corev1.PullPolicy
	}{{"nginx", corev1.PullAlways}, {"nginx:latest", corev1.PullAlways}, {"nginx:stable", corev1.PullIfNotPresent}, {"nginx:latest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", corev1.PullIfNotPresent}} {
		t.Run(tc.image, func(t *testing.T) {
			app.Spec.Image = tc.image
			d, err := desiredDeployment(app)
			if err != nil {
				t.Fatal(err)
			}
			pod := d.Spec.Template.Spec
			if len(pod.Containers) != 1 || len(pod.InitContainers) != 0 || pod.HostNetwork || pod.HostPID || pod.HostIPC || len(pod.Volumes) != 0 {
				t.Fatal("unexpected workload exposure or container count")
			}
			c := pod.Containers[0]
			if len(c.Command) != 0 || len(c.Args) != 0 || c.Resources.Requests.Memory().String() != "64Mi" || c.Resources.Limits.Memory().String() != "128Mi" {
				t.Fatal("unexpected command or memory projection")
			}
			rolling := d.Spec.Strategy.RollingUpdate
			if d.Spec.Strategy.Type != "RollingUpdate" || rolling == nil || rolling.MaxSurge.String() != "1" || rolling.MaxUnavailable.String() != "0" || *pod.TerminationGracePeriodSeconds != 30 {
				t.Fatal("unexpected rollout policy or grace period")
			}
			if c.ImagePullPolicy != tc.policy || c.Name != "app" || len(c.Ports) != 0 || c.Resources.Requests.Cpu().String() != "100m" || c.Resources.Limits.Cpu().String() != "500m" {
				t.Fatal("wrong managed container shape")
			}
			if *d.Spec.Replicas != 1 || d.Spec.MinReadySeconds != 10 || *d.Spec.ProgressDeadlineSeconds != 600 || *d.Spec.RevisionHistoryLimit != 3 || *d.Spec.Template.Spec.AutomountServiceAccountToken {
				t.Fatal("wrong deployment defaults")
			}
			port := int32(8080)
			app.Spec.Port = &port
			updated, err := desiredDeployment(app)
			if err != nil {
				t.Fatal(err)
			}
			if updated.Name != d.Name || updated.Spec.Selector.MatchLabels["paas.mhmirzaei.ir/application-uid"] != "test-uid" || updated.Spec.Template.Spec.Containers[0].Ports[0].Name != "app" {
				t.Fatal("unstable identity or port")
			}
			app.Spec.Port = nil
		})
	}
}
