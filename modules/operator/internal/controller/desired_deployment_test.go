package controller

import (
	"context"
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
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

func TestEquivalentResources(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "uid"}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "512M"}, Limits: api.Quantities{CPU: "250m", Memory: "512Mi"}}}}
	first, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	app.Spec.Resources.Requests.CPU = "0.1"
	equivalent, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	if !equality.Semantic.DeepEqual(first.Spec.Template, equivalent.Spec.Template) {
		t.Fatal("equivalent CPU changed template")
	}
	app.Spec.Resources.Requests.Memory = "512Mi"
	changed, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	if equality.Semantic.DeepEqual(first.Spec.Template, changed.Spec.Template) {
		t.Fatal("decimal and binary memory conflated")
	}
	r := first.Spec.Template.Spec.Containers[0].Resources
	if r.Requests.Cpu().Cmp(*r.Limits.Cpu()) >= 0 || r.Requests.Memory().Cmp(*r.Limits.Memory()) >= 0 {
		t.Fatal("independent requests and limits not preserved")
	}
}

func TestResourcesReconcile(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "uid", Generation: 1}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "512M"}, Limits: api.Quantities{CPU: "250m", Memory: "512Mi"}}}}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace, UID: "control", Generation: 1}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}, Intent: api.IntentRunning}}
	deployment, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	if err := controllerutil.SetControllerReference(app, deployment, scheme); err != nil {
		t.Fatal(err)
	}
	deployment.Annotations = map[string]string{"external": "retained"}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(app, control, deployment).Build()
	r := ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	var before appsv1.Deployment
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(deployment), &before); err != nil {
		t.Fatal(err)
	}
	app.Spec.Resources.Requests.CPU = "0.1"
	if err := r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	var same appsv1.Deployment
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(deployment), &same); err != nil {
		t.Fatal(err)
	}
	if same.ResourceVersion != before.ResourceVersion {
		t.Fatal("equivalent CPU patched deployment")
	}
	app.Spec.Resources.Requests.Memory = "512Mi"
	if err := r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	var after appsv1.Deployment
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(deployment), &after); err != nil {
		t.Fatal(err)
	}
	if after.ResourceVersion == before.ResourceVersion || equality.Semantic.DeepEqual(after.Spec.Template, before.Spec.Template) || after.Annotations["external"] != "retained" {
		t.Fatal("resource change not patched or metadata lost")
	}
}

func TestDesiredProbes(t *testing.T) {
	port := int32(80)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "uid"}, Spec: api.ApplicationSpec{Image: "nginx", Port: &port, Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}, Probe: &api.ProbeSpec{Startup: &api.HTTPPathProbe{Path: "/startup"}, Readiness: &api.HTTPPathProbe{Path: "/ready"}}}}
	d, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	c := d.Spec.Template.Spec.Containers[0]
	for _, x := range []struct {
		p        *corev1.Probe
		path     string
		failures int32
	}{{c.StartupProbe, "/startup", 60}, {c.ReadinessProbe, "/ready", 3}} {
		if x.p == nil || x.p.HTTPGet == nil || x.p.HTTPGet.Path != x.path || x.p.HTTPGet.Port.String() != "app" || x.p.HTTPGet.Scheme != corev1.URISchemeHTTP || x.p.TimeoutSeconds != 2 || x.p.PeriodSeconds != 5 || x.p.FailureThreshold != x.failures || x.p.SuccessThreshold != 1 || x.p.InitialDelaySeconds != 0 {
			t.Fatalf("incorrect probe: %#v", x.p)
		}
	}
	if c.LivenessProbe != nil || d.Spec.MinReadySeconds != 10 {
		t.Fatal("unexpected liveness or availability interval")
	}
	again, err := desiredDeployment(app.DeepCopy())
	if err != nil || !equality.Semantic.DeepEqual(d.Spec.Template, again.Spec.Template) {
		t.Fatal("identical probe changed template")
	}
	app.Spec.Probe.Readiness = nil
	removed, err := desiredDeployment(app)
	if err != nil || removed.Spec.Template.Spec.Containers[0].ReadinessProbe != nil || removed.Spec.Template.Spec.Containers[0].StartupProbe == nil {
		t.Fatal("probe removal failed")
	}
	app.Spec.Probe = nil
	app.Spec.Port = nil
	worker, err := desiredDeployment(app)
	if err != nil || worker.Spec.Template.Spec.Containers[0].StartupProbe != nil {
		t.Fatal("worker probe omission failed")
	}
	app.Spec.Probe = &api.ProbeSpec{Readiness: &api.HTTPPathProbe{Path: "/"}}
	if _, err = desiredDeployment(app); err == nil {
		t.Fatal("probe without port accepted")
	}
}

func TestProbeReconcile(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	port := int32(80)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "uid", Generation: 1}, Spec: api.ApplicationSpec{Image: "nginx", Port: &port, Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace, UID: "control", Generation: 1}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}, Intent: api.IntentRunning}}
	d, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	d.UID = "owned-deployment"
	if err = controllerutil.SetControllerReference(app, d, scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(app, control, d).Build()
	r := ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	app.Spec.Probe = &api.ProbeSpec{Startup: &api.HTTPPathProbe{Path: "/start"}, Readiness: &api.HTTPPathProbe{Path: "/ready"}}
	if err = r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	var first appsv1.Deployment
	if err = c.Get(t.Context(), client.ObjectKeyFromObject(d), &first); err != nil {
		t.Fatal(err)
	}
	if first.UID != d.UID || first.Spec.Template.Spec.Containers[0].ReadinessProbe == nil || first.Spec.Template.Spec.Containers[0].StartupProbe == nil {
		t.Fatal("probe update not applied")
	}
	if err = r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	var same appsv1.Deployment
	if err = c.Get(t.Context(), client.ObjectKeyFromObject(d), &same); err != nil || same.UID != d.UID || same.ResourceVersion != first.ResourceVersion {
		t.Fatal("identical probe update wrote deployment", err)
	}
	app.Spec.Probe.Readiness = nil
	if err = r.reconcileDeployment(t.Context(), app, control); err != nil {
		t.Fatal(err)
	}
	var removed appsv1.Deployment
	if err = c.Get(t.Context(), client.ObjectKeyFromObject(d), &removed); err != nil {
		t.Fatal(err)
	}
	container := removed.Spec.Template.Spec.Containers[0]
	if removed.UID != d.UID || container.ReadinessProbe != nil || container.StartupProbe == nil || container.LivenessProbe != nil {
		t.Fatal("probe removal changed wrong fields")
	}
	for _, probes := range []*api.ProbeSpec{
		{Startup: &api.HTTPPathProbe{Path: "/start"}, Readiness: &api.HTTPPathProbe{Path: "/ready"}},
		{Readiness: &api.HTTPPathProbe{Path: "/ready"}},
		nil,
	} {
		app.Spec.Probe = probes
		if err := r.reconcileDeployment(t.Context(), app, control); err != nil {
			t.Fatal(err)
		}
		var current appsv1.Deployment
		if err := c.Get(t.Context(), client.ObjectKeyFromObject(d), &current); err != nil {
			t.Fatal(err)
		}
		want := first.Spec.Template.Spec.Containers[0].DeepCopy()
		if probes == nil || probes.Startup == nil {
			want.StartupProbe = nil
		}
		if probes == nil {
			want.ReadinessProbe = nil
		}
		if current.UID != d.UID || !equality.Semantic.DeepEqual(*want, current.Spec.Template.Spec.Containers[0]) {
			t.Fatal("probe update changed the wrong fields or Deployment identity")
		}
	}
}
