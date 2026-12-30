package controller

import (
	"context"
	"errors"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestWorkloadSecurityProfile(t *testing.T) {
	for _, image := range []string{"nginx:latest", "nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652"} {
		t.Run(image, func(t *testing.T) {
			app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "uid"}, Spec: api.ApplicationSpec{Image: image, Port: new(int32), Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"}}}}
			*app.Spec.Port = 80
			d, err := desiredDeployment(app)
			if err != nil {
				t.Fatal(err)
			}
			p := d.Spec.Template.Spec
			if p.AutomountServiceAccountToken == nil || *p.AutomountServiceAccountToken || p.ServiceAccountName != "" || p.HostNetwork || p.HostPID || p.HostIPC || len(p.Volumes) != 0 || len(p.InitContainers) != 0 || len(p.Containers) != 1 {
				t.Fatal("unexpected pod security shape")
			}
			c := p.Containers[0]
			s := c.SecurityContext
			if s == nil || s.Privileged == nil || *s.Privileged || s.AllowPrivilegeEscalation == nil || *s.AllowPrivilegeEscalation || s.SeccompProfile == nil || s.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault || s.RunAsNonRoot != nil || s.ReadOnlyRootFilesystem != nil || s.Capabilities != nil || len(c.VolumeMounts) != 0 || len(c.Ports) != 1 || c.Ports[0].HostPort != 0 {
				t.Fatal("unexpected container security shape")
			}
		})
	}
}

func TestWorkloadSecurityProfileUpdate(t *testing.T) {
	s := runtime.NewScheme()
	if err := api.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "uid"}, Spec: api.ApplicationSpec{Image: "nginx:stable", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"}}}}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace, UID: "control"}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}, Intent: api.IntentRunning}}
	dep, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	if err := controllerutil.SetControllerReference(app, dep, s, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		t.Fatal(err)
	}
	pod := &dep.Spec.Template.Spec
	pod.HostNetwork, pod.HostPID, pod.HostIPC = true, true, true
	pod.ServiceAccountName = "unexpected"
	pod.AutomountServiceAccountToken = nil
	pod.Containers[0].SecurityContext = nil
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(app, control, dep).Build()
	r := ApplicationReconciler{Reader: c, Client: c, Protected: func(context.Context) error { return nil }}
	if err := r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(dep), dep); err != nil {
		t.Fatal(err)
	}
	pod = &dep.Spec.Template.Spec
	sec := pod.Containers[0].SecurityContext
	if pod.HostNetwork || pod.HostPID || pod.HostIPC || pod.ServiceAccountName != "" || pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken || sec == nil || sec.Privileged == nil || *sec.Privileged || sec.AllowPrivilegeEscalation == nil || *sec.AllowPrivilegeEscalation || sec.SeccompProfile == nil || sec.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
		t.Fatal("managed security settings not restored")
	}
	rv := dep.ResourceVersion
	if err := r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(dep), dep); err != nil || dep.ResourceVersion != rv {
		t.Fatal("no-op changed the workload")
	}

	for _, tc := range []struct {
		name   string
		mutate func(*corev1.PodSpec)
	}{
		{"host volume", func(p *corev1.PodSpec) {
			p.Volumes = []corev1.Volume{{Name: "external", VolumeSource: corev1.VolumeSource{HostPath: &corev1.HostPathVolumeSource{Path: "/"}}}}
		}},
		{"projected token", func(p *corev1.PodSpec) {
			p.Volumes = []corev1.Volume{{Name: "external", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Path: "token"}}}}}}}
		}},
		{"volume mount", func(p *corev1.PodSpec) {
			p.Containers[0].VolumeMounts = []corev1.VolumeMount{{Name: "external", MountPath: "/extra"}}
		}},
		{"init container", func(p *corev1.PodSpec) { p.InitContainers = []corev1.Container{{Name: "extra", Image: "nginx"}} }},
		{"added capability", func(p *corev1.PodSpec) {
			p.Containers[0].SecurityContext.Capabilities = &corev1.Capabilities{Add: []corev1.Capability{"NET_ADMIN"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			incompatible := dep.DeepCopy()
			tc.mutate(&incompatible.Spec.Template.Spec)
			other := fake.NewClientBuilder().WithScheme(s).WithObjects(app, control, incompatible).Build()
			reconciler := ApplicationReconciler{Reader: other, Client: other, Protected: r.Protected}
			var conflict *OwnershipConflict
			if err := reconciler.reconcileDeployment(t.Context(), app, control); !errors.As(err, &conflict) || conflict.Reason != "UnsupportedWorkloadProfile" {
				t.Fatalf("unexpected result: %v", err)
			}
			var after appsv1.Deployment
			if err := other.Get(t.Context(), client.ObjectKeyFromObject(incompatible), &after); err != nil || after.ResourceVersion != incompatible.ResourceVersion {
				t.Fatal("incompatible workload was modified")
			}
		})
	}
}
