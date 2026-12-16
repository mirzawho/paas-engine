package controller

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestRequireACurrentExecutionPodBeforeReportingReady separates a fresh Pod
// observation from potentially stale Deployment aggregate availability.
func TestRequireACurrentExecutionPodBeforeReportingReady(t *testing.T) {
	for _, mode := range []string{"empty", "old-only", "foreign-only", "terminating-only", "current healthy"} {
		t.Run(mode, func(t *testing.T) {
			f := newStatusFixture(t)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			d := f.deployment(t)
			// Deliberately patch only the aggregate. Unlike the healthy fixture helper,
			// these cases must control whether any eligible current Pod actually exists.
			d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
			if err := f.kube.Status().Update(context.Background(), d); err != nil {
				t.Fatal(err)
			}
			if mode != "empty" {
				rs, pod := currentStatusPod(d)
				pod.Status.Phase = corev1.PodRunning
				pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "application", Image: d.Spec.Template.Spec.Containers[0].Image, Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.Now()}}}}
				switch mode {
				case "old-only":
					rs.Spec.Template.Spec.Containers[0].Image = "nginx:prior"
					pod.Spec.Containers[0].Image = "nginx:prior"
					pod.Status.ContainerStatuses[0].Image = "nginx:prior"
				case "foreign-only":
					pod.OwnerReferences = nil
				case "terminating-only":
					pod.Finalizers = []string{"observer.example.test/hold"}
				}
				if err := f.kube.Create(context.Background(), rs); err != nil {
					t.Fatal(err)
				}
				if err := f.kube.Create(context.Background(), pod); err != nil {
					t.Fatal(err)
				}
				if mode == "terminating-only" {
					if err := f.kube.Delete(context.Background(), pod); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			if mode == "current healthy" {
				f.assertCondition(t, true, "Ready")
			} else {
				f.assertCondition(t, false, "Progressing")
			}
		})
	}
}
