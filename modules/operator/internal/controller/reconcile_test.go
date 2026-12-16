package controller

import (
	"context"
	"reflect"
	"strings"
	"testing"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	validation "k8s.io/apimachinery/pkg/util/validation"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// TestReconcileTheDesiredDeploymentWithoutNetworking checks the first workload
// path. Environment, networking and readiness are tested in their own slices.
func TestReconcileTheDesiredDeploymentWithoutNetworking(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	application := func() *paasv1alpha1.Application {
		return &paasv1alpha1.Application{
			TypeMeta:   metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"},
			ObjectMeta: metav1.ObjectMeta{Name: "example-" + strings.Repeat("a", 55), Namespace: "example-space", UID: "application-current", Generation: 1},
			Spec:       paasv1alpha1.ApplicationSpec{Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}},
		}
	}
	builder := func(app *paasv1alpha1.Application) *fake.ClientBuilder {
		return fake.NewClientBuilder().WithScheme(scheme).WithObjects(app).WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{})
	}
	reconcile := func(kube client.Client, app *paasv1alpha1.Application) error {
		r := &Reconciler{Client: kube, Scheme: scheme, IngressClassName: "traefik"}
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: app.Namespace, Name: app.Name}})
		return err
	}
	oneDeployment := func(kube client.Client) *appsv1.Deployment {
		t.Helper()
		var deployments appsv1.DeploymentList
		if err := kube.List(ctx, &deployments); err != nil {
			t.Fatal(err)
		}
		if len(deployments.Items) != 1 {
			t.Fatalf("got %d Deployments; want one", len(deployments.Items))
		}
		return deployments.Items[0].DeepCopy()
	}
	assertDesired := func(d *appsv1.Deployment, app *paasv1alpha1.Application) {
		t.Helper()
		if len(d.Name) > 63 || len(validation.IsDNS1123Label(d.Name)) != 0 {
			t.Error("Deployment name must be a nonempty DNS label no longer than 63 bytes")
		}
		if d.Namespace != app.Namespace {
			t.Error("Deployment namespace differs from Application")
		}
		if d.Spec.Replicas == nil || *d.Spec.Replicas != 1 {
			t.Error("Deployment must request one normal replica")
		}
		if d.Spec.MinReadySeconds != 10 || d.Spec.Template.Spec.RestartPolicy != corev1.RestartPolicyAlways {
			t.Error("Deployment lacks required readiness delay or continuous restart policy")
		}
		if d.Spec.Selector == nil || len(d.Spec.Selector.MatchLabels) == 0 {
			t.Fatal("Deployment requires a stable matching selector")
		}
		for key, value := range d.Spec.Selector.MatchLabels {
			if d.Spec.Template.Labels[key] != value {
				t.Error("Deployment selector does not match Pod template")
			}
		}
		if len(d.Spec.Template.Spec.Containers) != 1 {
			t.Fatalf("got %d application containers; want one", len(d.Spec.Template.Spec.Containers))
		}
		container := d.Spec.Template.Spec.Containers[0]
		if container.Name != "application" || container.Image != app.Spec.Image {
			t.Error("application container identity/image mismatch")
		}
		for name, quantity := range map[corev1.ResourceName]string{corev1.ResourceCPU: app.Spec.Resources.CPU, corev1.ResourceMemory: app.Spec.Resources.Memory} {
			want := resource.MustParse(quantity)
			request, limit := container.Resources.Requests[name], container.Resources.Limits[name]
			if request.Cmp(want) != 0 || limit.Cmp(want) != 0 {
				t.Errorf("%s request/limit must both equal the Application quantity", name)
			}
		}
		owner := metav1.GetControllerOf(d)
		if owner == nil || owner.UID != app.UID || owner.Name != app.Name || owner.Kind != "Application" || owner.APIVersion != paasv1alpha1.GroupVersion.String() {
			t.Error("Deployment must have this Application UID as controller owner")
		}
	}
	// Derive the target name from a real reconcile rather than guessing its hash.
	app := application()
	initial := builder(app).Build()
	if err := reconcile(initial, app); err != nil {
		t.Fatalf("initial reconcile failed: %v", err)
	}
	prototype := oneDeployment(initial)
	assertDesired(prototype, app)
	t.Run("managed changes stable identity and repeat convergence", func(t *testing.T) {
		deploymentWrites := 0
		kube := builder(app.DeepCopy()).WithObjects(prototype.DeepCopy()).WithInterceptorFuncs(interceptor.Funcs{
			Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
				if _, ok := obj.(*appsv1.Deployment); ok {
					deploymentWrites++
				}
				return c.Update(ctx, obj, opts...)
			},
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*appsv1.Deployment); ok {
					deploymentWrites++
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
		if err := reconcile(kube, app); err != nil {
			t.Fatal(err)
		}
		repeated := oneDeployment(kube)
		if deploymentWrites != 0 || !reflect.DeepEqual(repeated.Spec.Template, prototype.Spec.Template) {
			t.Error("no-op reconciliation wrote Deployment or changed Pod template")
		}
		var current paasv1alpha1.Application
		if err := kube.Get(ctx, client.ObjectKeyFromObject(app), &current); err != nil {
			t.Fatal(err)
		}
		current.Spec.Image = "nginx:stable"
		current.Spec.Resources = paasv1alpha1.Resources{CPU: "250m", Memory: "256Mi"}
		current.Generation = 2
		if err := kube.Update(ctx, &current); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, &current); err != nil {
			t.Fatal(err)
		}
		updated := oneDeployment(kube)
		assertDesired(updated, &current)
		if updated.Name != prototype.Name || !reflect.DeepEqual(updated.Spec.Selector, prototype.Spec.Selector) {
			t.Error("valid Spec change replaced stable identity/selector")
		}
		if deploymentWrites == 0 {
			t.Error("valid image/resource update did not update the Deployment")
		}
		if updated.Labels == nil {
			updated.Labels = map[string]string{}
		}
		updated.Labels["observer.example.test/note"] = "preserve"
		if updated.Annotations == nil {
			updated.Annotations = map[string]string{}
		}
		updated.Annotations["observer.example.test/note"] = "preserve"
		if err := kube.Update(ctx, updated); err != nil {
			t.Fatal(err)
		}
		before := updated.DeepCopy()
		deploymentWrites = 0
		if err := reconcile(kube, &current); err != nil {
			t.Fatal(err)
		}
		after := oneDeployment(kube)
		if after.Labels["observer.example.test/note"] != "preserve" || after.Annotations["observer.example.test/note"] != "preserve" {
			t.Error("unrelated metadata removed")
		}
		if deploymentWrites != 0 || !reflect.DeepEqual(before.Spec.Template, after.Spec.Template) {
			t.Error("converged Spec caused needless Deployment write/rollout")
		}
	})
	for _, tc := range []struct {
		name   string
		owners []metav1.OwnerReference
	}{
		{"ownerless", nil},
		{"foreign application", []metav1.OwnerReference{{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application", Name: "foreign", UID: "foreign-uid", Controller: boolPointer(true)}}},
		{"same name old UID", []metav1.OwnerReference{{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application", Name: app.Name, UID: "application-old", Controller: boolPointer(true)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			foreign := prototype.DeepCopy()
			foreign.OwnerReferences = tc.owners
			kube := builder(app.DeepCopy()).WithObjects(foreign).Build()
			before := oneDeployment(kube)
			if err := reconcile(kube, app); err == nil {
				t.Error("ownership conflict reported as success")
			}
			after := oneDeployment(kube)
			if !reflect.DeepEqual(before, after) {
				t.Error("foreign Deployment changed or adopted")
			}
		})
	}
	for _, tc := range []struct {
		name    string
		foreign bool
	}{
		{"AlreadyExists reread foreign owner", true}, {"AlreadyExists reread owned Deployment", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raced, reread := false, false
			raceObject := prototype.DeepCopy()
			raceObject.ResourceVersion = ""
			if tc.foreign {
				raceObject.OwnerReferences = nil
			}
			var racedSnapshot appsv1.Deployment
			kube := builder(app.DeepCopy()).WithInterceptorFuncs(interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if _, ok := obj.(*appsv1.Deployment); ok && raced {
						reread = true
					}
					return c.Get(ctx, key, obj, opts...)
				},
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					if _, ok := obj.(*appsv1.Deployment); !ok {
						return c.Create(ctx, obj, opts...)
					}
					if err := c.Create(ctx, raceObject); err != nil {
						return err
					}
					if err := c.Get(ctx, client.ObjectKeyFromObject(raceObject), &racedSnapshot); err != nil {
						return err
					}
					raced = true
					return apierrors.NewAlreadyExists(schema.GroupResource{Group: "apps", Resource: "deployments"}, raceObject.Name)
				},
			}).Build()
			err := reconcile(kube, app)
			if tc.foreign && err == nil {
				t.Error("create race adopted foreign Deployment")
			}
			if !tc.foreign && err != nil {
				t.Errorf("create race failed for legitimately owned Deployment: %v", err)
			}
			if !raced || !reread {
				t.Error("AlreadyExists did not trigger ownership reread")
			}
			after := oneDeployment(kube)
			if tc.foreign && !reflect.DeepEqual(&racedSnapshot, after) {
				t.Error("create race changed foreign Deployment")
			}
			if !tc.foreign {
				assertDesired(after, app)
			}
		})
	}
	t.Run("UID-derived execution identity", func(t *testing.T) {
		fresh := application()
		fresh.UID = "application-fresh"
		kube := builder(fresh).Build()
		if err := reconcile(kube, fresh); err != nil {
			t.Fatal(err)
		}
		d := oneDeployment(kube)
		assertDesired(d, fresh)
		if d.Name == prototype.Name || reflect.DeepEqual(d.Spec.Selector, prototype.Spec.Selector) {
			t.Error("different Application UID reused execution identity")
		}
	})
	for _, deleting := range []bool{false, true} {
		name := "missing Application"
		if deleting {
			name = "deleting Application"
		}
		t.Run(name, func(t *testing.T) {
			current := application()
			build := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{})
			if deleting {
				stamp := metav1.Now()
				current.DeletionTimestamp = &stamp
				current.Finalizers = []string{"example.test/hold"}
				build = build.WithObjects(current)
			}
			kube := build.Build()
			if err := reconcile(kube, current); err != nil {
				t.Errorf("absent/deleting Application reconcile failed: %v", err)
			}
			var list appsv1.DeploymentList
			if err := kube.List(ctx, &list); err != nil {
				t.Fatal(err)
			}
			if len(list.Items) != 0 {
				t.Error("missing/deleting Application created a new execution")
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }
