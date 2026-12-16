package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

type statusFixture struct {
	kube             client.Client
	app              *paasv1alpha1.Application
	scheme           *runtime.Scheme
	statusWrites     int
	mainStatusWrites int
	denyStatus       bool
	denyDeployment   bool
	denySecret       bool
	denyService      bool
	denyIngress      bool
	denyCleanup      bool
	manualPods       bool
}

func newStatusFixture(t *testing.T) *statusFixture {
	t.Helper()
	f := &statusFixture{scheme: runtime.NewScheme()}
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(f.scheme); err != nil {
			t.Fatal(err)
		}
	}
	f.app = &paasv1alpha1.Application{TypeMeta: metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"}, ObjectMeta: metav1.ObjectMeta{Name: "status-example", Namespace: "example-space", UID: "status-app-uid", Generation: 1}, Spec: paasv1alpha1.ApplicationSpec{Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}}}
	forbidden := func(resource string) error {
		return apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "synthetic-resource", errors.New("private-api-error-marker"))
	}
	f.kube = fake.NewClientBuilder().WithScheme(f.scheme).WithObjects(f.app).WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}, &corev1.Pod{}).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			switch object := obj.(type) {
			case *appsv1.Deployment:
				object.UID = "deployment-current"
				object.Generation = 7
			case *corev1.Secret:
				if f.denySecret {
					return forbidden("secrets")
				}
			case *corev1.Service:
				if f.denyService {
					return forbidden("services")
				}
			case *networkingv1.Ingress:
				if f.denyIngress {
					return forbidden("ingresses")
				}
			}
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if application, ok := obj.(*paasv1alpha1.Application); ok {
				var existing paasv1alpha1.Application
				if err := c.Get(ctx, client.ObjectKeyFromObject(application), &existing); err != nil {
					return err
				}
				if !apiequality.Semantic.DeepEqual(existing.Status, application.Status) {
					f.mainStatusWrites++
				}
			}
			return c.Update(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			d, ok := obj.(*appsv1.Deployment)
			if !ok {
				return c.Patch(ctx, obj, patch, opts...)
			}
			if f.denyDeployment {
				return forbidden("deployments")
			}
			var before appsv1.Deployment
			if err := c.Get(ctx, client.ObjectKeyFromObject(d), &before); err != nil {
				return err
			}
			if err := c.Patch(ctx, obj, patch, opts...); err != nil {
				return err
			}
			var after appsv1.Deployment
			if err := c.Get(ctx, client.ObjectKeyFromObject(d), &after); err != nil {
				return err
			}
			// The fake client does not implement API-server generation semantics.
			if !apiequality.Semantic.DeepEqual(before.Spec, after.Spec) {
				after.Generation = before.Generation + 1
				if err := c.Update(ctx, &after); err != nil {
					return err
				}
				d.Generation = after.Generation
				d.ResourceVersion = after.ResourceVersion
			}
			return nil
		},
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			if _, ok := obj.(*corev1.Service); ok && f.denyCleanup {
				return forbidden("services")
			}
			return c.Delete(ctx, obj, opts...)
		},
		SubResourceUpdate: func(ctx context.Context, c client.Client, name string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
			if _, ok := obj.(*paasv1alpha1.Application); ok && name == "status" {
				f.statusWrites++
				if f.denyStatus {
					return forbidden("applications/status")
				}
			}
			return c.SubResource(name).Update(ctx, obj, opts...)
		},
		SubResourcePatch: func(ctx context.Context, c client.Client, name string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if _, ok := obj.(*paasv1alpha1.Application); ok && name == "status" {
				f.statusWrites++
				if f.denyStatus {
					return forbidden("applications/status")
				}
			}
			return c.SubResource(name).Patch(ctx, obj, patch, opts...)
		},
	}).Build()
	return f
}

func (f *statusFixture) reconcile() error {
	r := &Reconciler{Client: f.kube, Scheme: f.scheme, IngressClassName: "test-class"}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: f.app.Namespace, Name: f.app.Name}})
	return err
}
func (f *statusFixture) deployment(t *testing.T) *appsv1.Deployment {
	t.Helper()
	var list appsv1.DeploymentList
	if err := f.kube.List(context.Background(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("got %d Deployments; want one", len(list.Items))
	}
	return list.Items[0].DeepCopy()
}
func (f *statusFixture) changeSpec(t *testing.T, change func(*paasv1alpha1.Application)) {
	t.Helper()
	if err := f.kube.Get(context.Background(), client.ObjectKeyFromObject(f.app), f.app); err != nil {
		t.Fatal(err)
	}
	change(f.app)
	f.app.Generation++
	if err := f.kube.Update(context.Background(), f.app); err != nil {
		t.Fatal(err)
	}
}
func (f *statusFixture) available(t *testing.T, change func(*appsv1.DeploymentStatus)) {
	t.Helper()
	d := f.deployment(t)
	d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
	if change != nil {
		change(&d.Status)
	}
	if err := f.kube.Status().Update(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if !f.manualPods && d.Status.ObservedGeneration == d.Generation && d.Status.Replicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.ReadyReplicas == 1 && d.Status.AvailableReplicas == 1 {
		f.currentReadyPod(t, d)
	}
}

// currentReadyPod simulates the workload controller's current execution for
// healthy Status fixtures. Attribution cases can own their Pod list explicitly.
func (f *statusFixture) currentReadyPod(t *testing.T, d *appsv1.Deployment) {
	t.Helper()
	rs, pod := currentStatusPod(d)
	revision := fmt.Sprintf("fixture-%d", d.Generation)
	rs.Name = revision + "-rs"
	rs.UID = types.UID(rs.Name + "-uid")
	rs.Labels["pod-template-hash"] = revision
	rs.Spec.Template.Labels["pod-template-hash"] = revision
	rs.Spec.Selector.MatchLabels["pod-template-hash"] = revision
	pod.Name = revision + "-pod"
	pod.UID = types.UID(pod.Name + "-uid")
	pod.OwnerReferences[0].Name = rs.Name
	pod.OwnerReferences[0].UID = rs.UID
	pod.Labels["pod-template-hash"] = revision
	pod.Status.Phase = corev1.PodRunning
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "application", Image: d.Spec.Template.Spec.Containers[0].Image, Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}
	for _, object := range []client.Object{rs, pod} {
		if err := f.kube.Create(context.Background(), object); err != nil && !apierrors.IsAlreadyExists(err) {
			t.Fatal(err)
		}
	}
}
func (f *statusFixture) assertCondition(t *testing.T, ready bool, reason string) *paasv1alpha1.Application {
	t.Helper()
	var current paasv1alpha1.Application
	if err := f.kube.Get(context.Background(), client.ObjectKeyFromObject(f.app), &current); err != nil {
		t.Fatal(err)
	}
	condition := meta.FindStatusCondition(current.Status.Conditions, "Ready")
	if condition == nil {
		t.Fatal("Application Ready condition was not written")
	}
	expected := metav1.ConditionFalse
	if ready {
		expected = metav1.ConditionTrue
	}
	if condition.Status != expected {
		t.Errorf("Ready=%s; want %s", condition.Status, expected)
	}
	if reason != "" && condition.Reason != reason {
		t.Errorf("Ready reason=%q; want %q", condition.Reason, reason)
	}
	if current.Status.ObservedGeneration != current.Generation || condition.ObservedGeneration != current.Generation {
		t.Error("Status does not identify the latest Application Spec generation")
	}
	raw, _ := json.Marshal(current.Status)
	if strings.Contains(string(raw), "private-api-error-marker") || strings.Contains(string(raw), "private-pod-marker") || strings.Contains(string(raw), "private-env-marker") {
		t.Error("Status disclosed a private input or raw runtime error message")
	}
	d := f.deployment(t)
	if d.Spec.Replicas == nil || *d.Spec.Replicas != 1 || d.Spec.Template.Spec.RestartPolicy != corev1.RestartPolicyAlways {
		t.Error("Status stopped execution or changed continuous recovery")
	}
	return &current
}

func TestReportReadinessOnlyForTheLatestConvergedSpec(t *testing.T) {
	f := newStatusFixture(t)
	if err := f.reconcile(); err != nil {
		t.Fatal(err)
	}
	f.assertCondition(t, false, "Progressing")
	f.available(t, nil)
	if err := f.reconcile(); err != nil {
		t.Fatal(err)
	}
	f.assertCondition(t, true, "Ready")
	f.changeSpec(t, func(app *paasv1alpha1.Application) { app.Spec.Image = "nginx:stable" })
	if err := f.reconcile(); err != nil {
		t.Fatal(err)
	}
	changed := f.deployment(t)
	if changed.Generation <= changed.Status.ObservedGeneration {
		t.Fatal("fake API did not simulate a new unobserved Deployment generation")
	}
	f.assertCondition(t, false, "Progressing")
	for _, tc := range []struct {
		name   string
		change func(*appsv1.DeploymentStatus)
	}{
		{"new generation observed but old replicas", func(s *appsv1.DeploymentStatus) { s.UpdatedReplicas = 0 }},
		{"new replica unready", func(s *appsv1.DeploymentStatus) { s.ReadyReplicas = 0 }},
		{"new replica unavailable", func(s *appsv1.DeploymentStatus) { s.AvailableReplicas = 0 }},
		{"old replica remains", func(s *appsv1.DeploymentStatus) { s.Replicas = 2 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.available(t, tc.change)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, false, "Progressing")
		})
	}
	f.available(t, nil)
	if err := f.reconcile(); err != nil {
		t.Fatal(err)
	}
	before := f.assertCondition(t, true, "Ready")
	writes := f.statusWrites
	if err := f.reconcile(); err != nil {
		t.Fatal(err)
	}
	after := f.assertCondition(t, true, "Ready")
	if f.statusWrites != writes || !reflect.DeepEqual(before.Status, after.Status) {
		t.Error("unchanged Status was rewritten or its transition time changed")
	}
	if f.statusWrites == 0 || f.mainStatusWrites != 0 {
		t.Error("Status must be persisted only through the Status subresource")
	}
	t.Run("denied Status write returns an observable error", func(t *testing.T) {
		f.denyStatus = true
		f.changeSpec(t, func(app *paasv1alpha1.Application) { app.Spec.Image = "nginx:latest" })
		if err := f.reconcile(); err == nil {
			t.Error("denied Status write was reported as success")
		}
		d := f.deployment(t)
		if d.Spec.Replicas == nil || *d.Spec.Replicas != 1 {
			t.Error("Status denial stopped execution")
		}
	})
	for _, failure := range []string{"Deployment apply", "ownership", "required Secret", "required Service", "required Ingress", "owned cleanup"} {
		t.Run(failure+" prevents Ready with safe Status", func(t *testing.T) {
			current := newStatusFixture(t)
			if err := current.reconcile(); err != nil {
				t.Fatal(err)
			}
			current.available(t, nil)
			if err := current.reconcile(); err != nil {
				t.Fatal(err)
			}
			current.assertCondition(t, true, "Ready")
			switch failure {
			case "Deployment apply":
				current.denyDeployment = true
				current.changeSpec(t, func(app *paasv1alpha1.Application) { app.Spec.Image = "nginx:stable" })
			case "ownership":
				d := current.deployment(t)
				d.OwnerReferences[0].UID = "old-uid"
				if err := current.kube.Update(context.Background(), d); err != nil {
					t.Fatal(err)
				}
			case "required Secret":
				current.denySecret = true
				current.changeSpec(t, func(app *paasv1alpha1.Application) {
					if err := json.Unmarshal([]byte(`[{"name":"TOKEN","value":"private-env-marker","secret":true}]`), &app.Spec.Env); err != nil {
						t.Fatal(err)
					}
				})
			case "required Service":
				current.denyService = true
				current.changeSpec(t, func(app *paasv1alpha1.Application) { p := int32(80); app.Spec.Port = &p })
			case "required Ingress":
				current.denyIngress = true
				current.changeSpec(t, func(app *paasv1alpha1.Application) {
					p := int32(80)
					domain := "app.example.test"
					app.Spec.Port = &p
					app.Spec.Domain = &domain
				})
			case "owned cleanup":
				current.denyCleanup = true
				d := current.deployment(t)
				service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: d.Name, Namespace: current.app.Namespace, UID: "cleanup-service-uid", OwnerReferences: append([]metav1.OwnerReference(nil), d.OwnerReferences...)}}
				if err := current.kube.Create(context.Background(), service); err != nil {
					t.Fatal(err)
				}
			}
			if err := current.reconcile(); err == nil {
				t.Error("resource failure reported as success")
			}
			reason := "PermissionDenied"
			if failure == "ownership" {
				reason = "OwnershipConflict"
			}
			current.assertCondition(t, false, reason)
		})
	}
	for _, kind := range []string{"ConfigMap", "Secret"} {
		t.Run("missing base "+kind+" prevents Ready and recovers unchanged Spec", func(t *testing.T) {
			f := newStatusFixture(t)
			f.changeSpec(t, func(app *paasv1alpha1.Application) {
				app.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: kind, Name: "required-base"}
			})
			generation := f.app.Generation
			if err := f.reconcile(); err == nil {
				t.Error("initially missing base reported success")
			}
			var missing paasv1alpha1.Application
			if err := f.kube.Get(context.Background(), client.ObjectKeyFromObject(f.app), &missing); err != nil {
				t.Fatal(err)
			}
			condition := meta.FindStatusCondition(missing.Status.Conditions, "Ready")
			if condition == nil || condition.Status != metav1.ConditionFalse || condition.Reason != "ReconcileFailed" || condition.ObservedGeneration != generation || missing.Status.ObservedGeneration != generation {
				t.Error("initial missing source lacks current safe ReconcileFailed Status")
			}
			var deployments appsv1.DeploymentList
			if err := f.kube.List(context.Background(), &deployments); err != nil || len(deployments.Items) != 0 {
				t.Fatal("initial missing base created an execution with silent fallback")
			}
			metadata := metav1.ObjectMeta{Name: "required-base", Namespace: f.app.Namespace, Labels: map[string]string{"example.test/preserve": "external"}}
			var source client.Object = &corev1.ConfigMap{ObjectMeta: metadata, Data: map[string]string{"BASE": "synthetic-base"}}
			if kind == "Secret" {
				source = &corev1.Secret{ObjectMeta: metadata, Data: map[string][]byte{"BASE": []byte("private-env-marker")}}
			}
			createAndConverge := func() {
				t.Helper()
				source.SetResourceVersion("")
				if err := f.kube.Create(context.Background(), source); err != nil {
					t.Fatal(err)
				}
				if err := f.reconcile(); err != nil {
					t.Fatal(err)
				}
				f.available(t, nil)
				if err := f.reconcile(); err != nil {
					t.Fatal(err)
				}
				actual := f.assertCondition(t, true, "Ready")
				if actual.Generation != generation {
					t.Error("base recovery required an Application Spec change")
				}
			}
			createAndConverge()
			before := f.deployment(t)
			if err := f.kube.Delete(context.Background(), source); err != nil {
				t.Fatal(err)
			}
			if err := f.reconcile(); err == nil {
				t.Error("deleted required base reported success")
			}
			f.assertCondition(t, false, "ReconcileFailed")
			after := f.deployment(t)
			if !reflect.DeepEqual(before.Spec, after.Spec) {
				t.Error("missing base damaged the previous execution")
			}
			createAndConverge()
			actual := source.DeepCopyObject().(client.Object)
			if err := f.kube.Get(context.Background(), client.ObjectKeyFromObject(source), actual); err != nil || !reflect.DeepEqual(source, actual) {
				t.Error("recovery modified the externally supplied base")
			}
		})
	}
	for _, kind := range []string{"Deployment", "Service", "Ingress", "ConfigMap", "Secret", "base ConfigMap", "base Secret"} {
		t.Run("required "+kind+" retained in deletion prevents Ready", func(t *testing.T) {
			f := newStatusFixture(t)
			if kind == "Service" || kind == "Ingress" {
				f.changeSpec(t, func(app *paasv1alpha1.Application) {
					port := int32(80)
					app.Spec.Port = &port
					if kind == "Ingress" {
						domain := "app.example.test"
						app.Spec.Domain = &domain
					}
				})
			}
			if kind == "ConfigMap" || kind == "Secret" {
				f.changeSpec(t, func(app *paasv1alpha1.Application) {
					if err := json.Unmarshal([]byte(`[{"name":"PUBLIC","value":"one"},{"name":"TOKEN","value":"synthetic-value","secret":true}]`), &app.Spec.Env); err != nil {
						t.Fatal(err)
					}
				})
			}
			if strings.HasPrefix(kind, "base ") {
				var base client.Object
				metadata := metav1.ObjectMeta{Name: "held-base", Namespace: f.app.Namespace, UID: "base-resource-uid", OwnerReferences: []metav1.OwnerReference{{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application", Name: "another-consumer", UID: "another-app-uid", Controller: boolPointer(true)}}}
				baseKind := strings.TrimPrefix(kind, "base ")
				if baseKind == "ConfigMap" {
					base = &corev1.ConfigMap{ObjectMeta: metadata, Data: map[string]string{"BASE": "value"}}
				} else {
					base = &corev1.Secret{ObjectMeta: metadata, Data: map[string][]byte{"BASE": []byte("synthetic-value")}}
				}
				if err := f.kube.Create(context.Background(), base); err != nil {
					t.Fatal(err)
				}
				f.changeSpec(t, func(app *paasv1alpha1.Application) {
					app.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: baseKind, Name: base.GetName()}
				})
			}
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.available(t, nil)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, true, "Ready")
			target := requiredStatusResource(t, f, kind)
			target.SetFinalizers([]string{"observer.example.test/hold"})
			if target.GetUID() == "" {
				target.SetUID("held-resource-uid")
			}
			if err := f.kube.Update(context.Background(), target); err != nil {
				t.Fatal(err)
			}
			// A source metadata update can itself cause a rollout. Complete that
			// rollout before deletion, so the active-resource invariant is isolated.
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.available(t, nil)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, true, "Ready")
			if err := f.kube.Get(context.Background(), client.ObjectKeyFromObject(target), target); err != nil {
				t.Fatal(err)
			}
			owners := append([]metav1.OwnerReference(nil), target.GetOwnerReferences()...)
			if err := f.kube.Delete(context.Background(), target); err != nil {
				t.Fatal(err)
			}
			assertStatusResourceRetained(t, f, target, owners)
			_ = f.reconcile()
			// Even a reported available current Deployment cannot compensate for a
			// required source that still exists only because a finalizer holds it.
			f.available(t, nil)
			_ = f.reconcile()
			f.assertCondition(t, false, "")
			assertStatusResourceRetained(t, f, target, owners)
		})
	}
	for _, kind := range []string{"Service", "Ingress", "obsolete ConfigMap", "obsolete Secret"} {
		t.Run("owned "+kind+" cleanup waits for actual absence", func(t *testing.T) {
			f := newStatusFixture(t)
			environment := strings.HasPrefix(kind, "obsolete ")
			if environment {
				f.changeSpec(t, func(app *paasv1alpha1.Application) {
					if err := json.Unmarshal([]byte(`[{"name":"PUBLIC","value":"one"},{"name":"TOKEN","value":"synthetic-value","secret":true}]`), &app.Spec.Env); err != nil {
						t.Fatal(err)
					}
				})
			} else {
				f.changeSpec(t, func(app *paasv1alpha1.Application) {
					port := int32(80)
					app.Spec.Port = &port
					if kind == "Ingress" {
						domain := "app.example.test"
						app.Spec.Domain = &domain
					}
				})
			}
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.available(t, nil)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, true, "Ready")
			target := requiredStatusResource(t, f, strings.TrimPrefix(kind, "obsolete "))
			target.SetFinalizers([]string{"observer.example.test/hold"})
			if target.GetUID() == "" {
				target.SetUID("held-cleanup-resource-uid")
			}
			if err := f.kube.Update(context.Background(), target); err != nil {
				t.Fatal(err)
			}
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.available(t, nil)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, true, "Ready")
			owners := append([]metav1.OwnerReference(nil), target.GetOwnerReferences()...)
			f.changeSpec(t, func(app *paasv1alpha1.Application) {
				if environment {
					app.Spec.Env = nil
					if err := json.Unmarshal([]byte(`[{"name":"PUBLIC","value":"two"},{"name":"TOKEN","value":"another-synthetic-value","secret":true}]`), &app.Spec.Env); err != nil {
						t.Fatal(err)
					}
				} else {
					app.Spec.Domain = nil
					if kind == "Service" {
						app.Spec.Port = nil
					}
				}
			})
			_ = f.reconcile()
			f.available(t, nil)
			_ = f.reconcile()
			assertStatusResourceRetained(t, f, target, owners)
			f.assertCondition(t, false, "")
		})
	}
}

// requiredStatusResource obtains actual managed names from resource wiring.
func requiredStatusResource(t *testing.T, f *statusFixture, kind string) client.Object {
	t.Helper()
	d := f.deployment(t)
	var object client.Object
	key := client.ObjectKeyFromObject(d)
	switch kind {
	case "Deployment":
		return d
	case "Service":
		object = &corev1.Service{}
	case "Ingress":
		object = &networkingv1.Ingress{}
	case "base ConfigMap":
		object = &corev1.ConfigMap{}
		key.Name = f.app.Spec.BaseEnv.Name
	case "base Secret":
		object = &corev1.Secret{}
		key.Name = f.app.Spec.BaseEnv.Name
	case "ConfigMap", "Secret":
		key.Name = ""
		for _, entry := range d.Spec.Template.Spec.Containers[0].Env {
			if entry.ValueFrom == nil {
				continue
			}
			if kind == "ConfigMap" && entry.ValueFrom.ConfigMapKeyRef != nil {
				object = &corev1.ConfigMap{}
				key.Name = entry.ValueFrom.ConfigMapKeyRef.Name
				break
			}
			if kind == "Secret" && entry.ValueFrom.SecretKeyRef != nil {
				object = &corev1.Secret{}
				key.Name = entry.ValueFrom.SecretKeyRef.Name
				break
			}
		}
		if key.Name == "" {
			t.Fatalf("current %s reference missing from fixture", kind)
		}
	default:
		t.Fatalf("unknown test resource kind %s", kind)
	}
	if err := f.kube.Get(context.Background(), key, object); err != nil {
		t.Fatal(err)
	}
	return object
}

func assertStatusResourceRetained(t *testing.T, f *statusFixture, target client.Object, owners []metav1.OwnerReference) {
	t.Helper()
	actual := target.DeepCopyObject().(client.Object)
	if err := f.kube.Get(context.Background(), client.ObjectKeyFromObject(target), actual); err != nil {
		t.Fatal("held test resource unexpectedly disappeared")
	}
	if actual.GetDeletionTimestamp() == nil || !reflect.DeepEqual(actual.GetFinalizers(), []string{"observer.example.test/hold"}) || !reflect.DeepEqual(actual.GetOwnerReferences(), owners) {
		t.Error("held resource must retain its deletion timestamp, foreign finalizer and owners")
	}
}

func TestAttributePodFailuresToTheCurrentUIDChainAndExecution(t *testing.T) {
	cases := []struct {
		name                string
		waiting, terminated string
		exit                int32
		expected            string
		ready               bool
		ordinary            bool
	}{
		{name: "image pull", waiting: "ErrImagePull", expected: "ImagePullFailed"},
		{name: "image backoff", waiting: "ImagePullBackOff", expected: "ImagePullFailed"},
		{name: "configuration preparation", waiting: "CreateContainerConfigError", expected: "ContainerPreparationFailed"},
		{name: "container preparation", waiting: "CreateContainerError", expected: "ContainerPreparationFailed"},
		{name: "crash backoff", waiting: "CrashLoopBackOff", expected: "CrashLoopBackOff"},
		{name: "OOM", terminated: "OOMKilled", exit: 137, expected: "OOMKilled"},
		{name: "zero exit", terminated: "Completed", exit: 0, expected: "ProcessExited"},
		{name: "nonzero exit", terminated: "Error", exit: 1, expected: "ProcessExited"},
		{name: "ordinary pending", expected: "Progressing", ordinary: true},
		{name: "container creating", waiting: "ContainerCreating", expected: "Progressing", ordinary: true},
		{name: "healthy current execution", expected: "Ready", ready: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newStatusFixture(t)
			f.manualPods = true
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.available(t, func(s *appsv1.DeploymentStatus) {
				if !tc.ready {
					s.ReadyReplicas = 0
					s.AvailableReplicas = 0
				}
			})
			d := f.deployment(t)
			rs, pod := currentStatusPod(d)
			pod.Status.Phase = corev1.PodPending
			state := corev1.ContainerState{}
			if tc.waiting != "" {
				state.Waiting = &corev1.ContainerStateWaiting{Reason: tc.waiting, Message: "private-pod-marker"}
			}
			if tc.terminated != "" {
				state.Terminated = &corev1.ContainerStateTerminated{Reason: tc.terminated, ExitCode: tc.exit, Message: "private-pod-marker"}
			}
			if tc.ready {
				pod.Status.Phase = corev1.PodRunning
				state.Running = &corev1.ContainerStateRunning{}
			}
			pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "application", Image: d.Spec.Template.Spec.Containers[0].Image, State: state, Ready: tc.ready}}
			if err := f.kube.Create(context.Background(), rs); err != nil {
				t.Fatal(err)
			}
			if err := f.kube.Create(context.Background(), pod); err != nil {
				t.Fatal(err)
			}
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, tc.ready, tc.expected)
		})
	}
	for _, mode := range []string{"old revision after new ready", "wrong ReplicaSet UID", "wrong Deployment UID", "foreign Pod", "stale environment annotation", "annotation-only old ReplicaSet", "Pod-Spec-only old ReplicaSet"} {
		t.Run(mode, func(t *testing.T) {
			f := newStatusFixture(t)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			old := f.deployment(t)
			f.changeSpec(t, func(app *paasv1alpha1.Application) { app.Spec.Image = "nginx:stable" })
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.available(t, nil)
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, true, "Ready")
			d := f.deployment(t)
			rs, pod := currentStatusPod(d)
			switch mode {
			case "old revision after new ready":
				rs, pod = currentStatusPod(old)
			case "wrong ReplicaSet UID":
				pod.OwnerReferences[0].UID = "wrong-rs-uid"
			case "wrong Deployment UID":
				rs.OwnerReferences[0].UID = "wrong-deployment-uid"
			case "foreign Pod":
				pod.OwnerReferences = nil
			case "annotation-only old ReplicaSet":
				if rs.Spec.Template.Annotations == nil {
					rs.Spec.Template.Annotations = map[string]string{}
				}
				rs.Spec.Template.Annotations["observer.example.test/restartedAt"] = "old"
				pod.Annotations["observer.example.test/restartedAt"] = "old"
			case "Pod-Spec-only old ReplicaSet":
				rs.Spec.Template.Spec.NodeSelector = map[string]string{"observer.example.test/pool": "old"}
				pod.Spec.NodeSelector = map[string]string{"observer.example.test/pool": "old"}
			case "stale environment annotation":
				if rs.Spec.Template.Annotations == nil {
					rs.Spec.Template.Annotations = map[string]string{}
				}
				rs.Spec.Template.Annotations[envGenerationAnnotation] = "old"
				pod.Annotations = map[string]string{envGenerationAnnotation: "old"}
			}
			pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "application", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "private-pod-marker"}}}}
			if err := f.kube.Create(context.Background(), rs); err != nil {
				t.Fatal(err)
			}
			if err := f.kube.Create(context.Background(), pod); err != nil {
				t.Fatal(err)
			}
			if err := f.reconcile(); err != nil {
				t.Fatal(err)
			}
			f.assertCondition(t, true, "Ready")
		})
	}
}

func currentStatusPod(d *appsv1.Deployment) (*appsv1.ReplicaSet, *corev1.Pod) {
	controller := true
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "current-replicaset", Namespace: d.Namespace, UID: "replicaset-current", OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: d.Name, UID: d.UID, Controller: &controller}}}, Spec: appsv1.ReplicaSetSpec{Selector: d.Spec.Selector.DeepCopy(), Template: *d.Spec.Template.DeepCopy()}}
	labels := map[string]string{}
	for k, v := range d.Spec.Template.Labels {
		labels[k] = v
	}
	labels["pod-template-hash"] = "synthetic-revision"
	rs.Labels = map[string]string{}
	for key, value := range labels {
		rs.Labels[key] = value
	}
	rs.Spec.Template.Labels = map[string]string{}
	for key, value := range labels {
		rs.Spec.Template.Labels[key] = value
	}
	rs.Spec.Selector.MatchLabels["pod-template-hash"] = "synthetic-revision"
	annotations := map[string]string{}
	for k, v := range d.Spec.Template.Annotations {
		annotations[k] = v
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "current-pod", Namespace: d.Namespace, UID: "pod-current", Labels: labels, Annotations: annotations, OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: rs.Name, UID: rs.UID, Controller: &controller}}}, Spec: *d.Spec.Template.Spec.DeepCopy()}
	return rs, pod
}
