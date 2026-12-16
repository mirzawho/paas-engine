package controller

import (
	"context"
	"reflect"
	"testing"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// TestConvergeOptionalServiceAndIngressResources tests API-level networking.
// Real Ingress-to-process HTTP acceptance requires the installed Operator.
func TestConvergeOptionalServiceAndIngressResources(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	port := func(value int32) *int32 { return &value }
	domain := func(value string) *string { return &value }
	app := &paasv1alpha1.Application{TypeMeta: metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"}, ObjectMeta: metav1.ObjectMeta{Name: "network-example", Namespace: "example-space", UID: "network-app-uid", Generation: 1}, Spec: paasv1alpha1.ApplicationSpec{Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}}}
	builder := func(current *paasv1alpha1.Application) *fake.ClientBuilder {
		return fake.NewClientBuilder().WithScheme(scheme).WithObjects(current).WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{})
	}
	reconcile := func(kube client.Client, current *paasv1alpha1.Application) error {
		r := &Reconciler{Client: kube, Scheme: scheme, IngressClassName: "class-from-config"}
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: current.Namespace, Name: current.Name}})
		return err
	}
	oneDeployment := func(t *testing.T, kube client.Client) *appsv1.Deployment {
		t.Helper()
		var list appsv1.DeploymentList
		if err := kube.List(ctx, &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 1 {
			t.Fatalf("got %d Deployments; want one", len(list.Items))
		}
		return list.Items[0].DeepCopy()
	}
	oneService := func(t *testing.T, kube client.Client) *corev1.Service {
		t.Helper()
		var list corev1.ServiceList
		if err := kube.List(ctx, &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 1 {
			t.Fatalf("got %d Services; want one", len(list.Items))
		}
		return list.Items[0].DeepCopy()
	}
	oneIngress := func(t *testing.T, kube client.Client) *networkingv1.Ingress {
		t.Helper()
		var list networkingv1.IngressList
		if err := kube.List(ctx, &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 1 {
			t.Fatalf("got %d Ingresses; want one", len(list.Items))
		}
		return list.Items[0].DeepCopy()
	}
	owned := func(t *testing.T, object client.Object, current *paasv1alpha1.Application) {
		t.Helper()
		owner := metav1.GetControllerOf(object)
		if object.GetNamespace() != current.Namespace || owner == nil || owner.Name != current.Name || owner.UID != current.UID || owner.Kind != "Application" || owner.APIVersion != paasv1alpha1.GroupVersion.String() {
			t.Error("network resource is not controlled by the same Application UID and namespace")
		}
	}
	checkService := func(t *testing.T, kube client.Client, current *paasv1alpha1.Application) *corev1.Service {
		t.Helper()
		service := oneService(t, kube)
		owned(t, service, current)
		if service.Spec.Type != corev1.ServiceTypeClusterIP || len(service.Spec.Ports) != 1 {
			t.Fatal("expected one ClusterIP Service TCP port")
		}
		p := service.Spec.Ports[0]
		if p.Port != *current.Spec.Port || p.Protocol != corev1.ProtocolTCP || p.TargetPort.Type != intstr.Int || p.TargetPort.IntVal != *current.Spec.Port {
			t.Error("Service port/targetPort/protocol differs from explicit Application port")
		}
		deployment := oneDeployment(t, kube)
		if len(service.Spec.Selector) == 0 {
			t.Error("Service has no UID-derived Pod selector")
		}
		for key, value := range service.Spec.Selector {
			if deployment.Spec.Template.Labels[key] != value {
				t.Error("Service selector does not match this Application Pod template")
			}
		}
		if len(deployment.Spec.Template.Spec.Containers) != 1 {
			t.Fatal("expected one application container")
		}
		ports := deployment.Spec.Template.Spec.Containers[0].Ports
		if len(ports) != 1 || ports[0].ContainerPort != *current.Spec.Port || ports[0].Protocol != corev1.ProtocolTCP {
			t.Error("explicit port was not declared on the application container")
		}
		return service
	}
	checkIngress := func(t *testing.T, kube client.Client, current *paasv1alpha1.Application) *networkingv1.Ingress {
		t.Helper()
		ingress := oneIngress(t, kube)
		owned(t, ingress, current)
		service := checkService(t, kube, current)
		if ingress.Spec.IngressClassName == nil || *ingress.Spec.IngressClassName != "class-from-config" {
			t.Error("Ingress class did not come from installation configuration")
		}
		if len(ingress.Spec.TLS) != 0 || len(ingress.Spec.Rules) != 1 {
			t.Fatal("expected one standard HTTP Ingress rule without TLS")
		}
		rule := ingress.Spec.Rules[0]
		if current.Spec.Domain == nil || rule.Host != *current.Spec.Domain || rule.HTTP == nil || len(rule.HTTP.Paths) != 1 {
			t.Fatal("Ingress hostname/path rule differs from current Spec")
		}
		path := rule.HTTP.Paths[0]
		if path.Path != "/" || path.PathType == nil || *path.PathType != networkingv1.PathTypePrefix || path.Backend.Service == nil || path.Backend.Service.Name != service.Name || path.Backend.Service.Port.Number != *current.Spec.Port {
			t.Error("Ingress / Prefix backend does not route to the matching Service and explicit port")
		}
		return ingress
	}
	updateApp := func(t *testing.T, kube client.Client, current *paasv1alpha1.Application, change func(*paasv1alpha1.Application)) {
		t.Helper()
		if err := kube.Get(ctx, client.ObjectKeyFromObject(current), current); err != nil {
			t.Fatal(err)
		}
		change(current)
		current.Generation++
		if err := kube.Update(ctx, current); err != nil {
			t.Fatal(err)
		}
	}
	initial := builder(app.DeepCopy()).Build()
	if err := reconcile(initial, app); err != nil {
		t.Fatal(err)
	}
	deployment := oneDeployment(t, initial)
	var absentServices corev1.ServiceList
	var absentIngresses networkingv1.IngressList
	if err := initial.List(ctx, &absentServices); err != nil {
		t.Fatal(err)
	}
	if err := initial.List(ctx, &absentIngresses); err != nil {
		t.Fatal(err)
	}
	if len(absentServices.Items) != 0 || len(absentIngresses.Items) != 0 || len(deployment.Spec.Template.Spec.Containers[0].Ports) != 0 {
		t.Error("absent port/domain inferred networking or container ports")
	}
	updateApp(t, initial, app, func(current *paasv1alpha1.Application) { current.Spec.Port = port(80) })
	if err := reconcile(initial, app); err != nil {
		t.Fatal(err)
	}
	prototypeService := checkService(t, initial, app)
	prototypeDeployment := oneDeployment(t, initial)

	baseline := func(t *testing.T, withDomain bool) (*paasv1alpha1.Application, client.Client, *corev1.Service, *networkingv1.Ingress) {
		t.Helper()
		current := app.DeepCopy()
		if withDomain {
			current.Spec.Domain = domain("app.example.test")
			current.Generation++
		}
		kube := builder(current).Build()
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		service := checkService(t, kube, current)
		var ingress *networkingv1.Ingress
		if withDomain {
			ingress = checkIngress(t, kube, current)
		}
		return current, kube, service, ingress
	}
	t.Run("port changes preserve allocations and metadata without no-op writes", func(t *testing.T) {
		writes := 0
		current := app.DeepCopy()
		kube := builder(current).WithObjects(prototypeDeployment.DeepCopy(), prototypeService.DeepCopy()).WithInterceptorFuncs(interceptor.Funcs{
			Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
				if _, ok := obj.(*corev1.Service); ok {
					writes++
				}
				return c.Update(ctx, obj, opts...)
			},
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*corev1.Service); ok {
					writes++
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
		service := oneService(t, kube)
		service.Spec.ClusterIP = "10.0.0.42"
		service.Spec.ClusterIPs = []string{"10.0.0.42"}
		if service.Labels == nil {
			service.Labels = map[string]string{}
		}
		service.Labels["observer.example.test/note"] = "preserve"
		service.Annotations = map[string]string{"observer.example.test/note": "preserve"}
		if err := kube.Update(ctx, service); err != nil {
			t.Fatal(err)
		}
		updateApp(t, kube, current, func(current *paasv1alpha1.Application) { current.Spec.Port = port(8080) })
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		after := checkService(t, kube, current)
		if after.Name != prototypeService.Name || after.Spec.ClusterIP != "10.0.0.42" || !reflect.DeepEqual(after.Spec.ClusterIPs, []string{"10.0.0.42"}) || after.Labels["observer.example.test/note"] != "preserve" || after.Annotations["observer.example.test/note"] != "preserve" {
			t.Error("Service change lost stable identity, allocated fields or unrelated metadata")
		}
		before := after.DeepCopy()
		writes = 0
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		if writes != 0 || !reflect.DeepEqual(before, oneService(t, kube)) {
			t.Error("no-op Service reconciliation rewrote the resource")
		}
	})
	t.Run("domain transitions route and remove only owned networking", func(t *testing.T) {
		current, kube, service, ingress := baseline(t, true)
		updateApp(t, kube, current, func(current *paasv1alpha1.Application) {
			current.Spec.Domain = domain("next.example.test")
			current.Spec.Port = port(8080)
		})
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		updated := checkIngress(t, kube, current)
		if updated.Name != ingress.Name {
			t.Error("valid domain change replaced stable Ingress identity")
		}
		updateApp(t, kube, current, func(current *paasv1alpha1.Application) { current.Spec.Domain = nil })
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		var removed networkingv1.Ingress
		if err := kube.Get(ctx, client.ObjectKeyFromObject(updated), &removed); !apierrors.IsNotFound(err) {
			t.Error("domain removal did not remove the owned Ingress")
		}
		if checkService(t, kube, current).Name != service.Name || oneDeployment(t, kube).Name != prototypeDeployment.Name {
			t.Error("domain removal damaged Service or Deployment")
		}
		updateApp(t, kube, current, func(current *paasv1alpha1.Application) { current.Spec.Port = nil })
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		var removedService corev1.Service
		if err := kube.Get(ctx, client.ObjectKeyFromObject(service), &removedService); !apierrors.IsNotFound(err) {
			t.Error("port/domain removal did not remove the owned Service")
		}
		if oneDeployment(t, kube).Name != prototypeDeployment.Name {
			t.Error("network removal removed the Deployment")
		}
	})
	for _, kind := range []string{"Service", "Ingress"} {
		for _, state := range []string{"ownerless", "foreign", "old UID"} {
			for _, required := range []bool{false, true} {
				name := kind + " " + state + " extraneous"
				if required {
					name = kind + " " + state + " required"
				}
				t.Run(name, func(t *testing.T) {
					current, original, service, ingress := baseline(t, kind == "Ingress")
					var target client.Object
					if kind == "Service" {
						target = service
					} else {
						target = ingress
					}
					if state == "ownerless" {
						target.SetOwnerReferences(nil)
					} else {
						refs := target.GetOwnerReferences()
						refs[0].UID = "old-uid"
						if state == "foreign" {
							refs[0].Name = "another-application"
						}
						target.SetOwnerReferences(refs)
					}
					if !required {
						current.Spec.Domain = nil
						if kind == "Service" {
							current.Spec.Port = nil
						}
						current.Generation++
					}
					objects := []client.Object{oneDeployment(t, original)}
					if kind == "Ingress" {
						objects = append(objects, service)
					}
					objects = append(objects, target)
					kube := builder(current).WithObjects(objects...).Build()
					before := target.DeepCopyObject().(client.Object)
					if err := kube.Get(ctx, client.ObjectKeyFromObject(target), before); err != nil {
						t.Fatal(err)
					}
					if err := reconcile(kube, current); err == nil {
						t.Error("foreign required/extraneous networking did not return a conflict")
					}
					after := target.DeepCopyObject().(client.Object)
					if err := kube.Get(ctx, client.ObjectKeyFromObject(target), after); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(before, after) {
						t.Error("foreign network resource changed, deleted or adopted")
					}
				})
			}
		}
	}
	t.Run("owned network deletion uses UID and resourceVersion preconditions", func(t *testing.T) {
		current, original, service, ingress := baseline(t, true)
		service.UID = "service-resource-uid"
		ingress.UID = "ingress-resource-uid"
		current.Spec.Port = nil
		current.Spec.Domain = nil
		current.Generation++
		deletions := 0
		kube := builder(current).WithObjects(oneDeployment(t, original), service, ingress).WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				switch obj.(type) {
				case *corev1.Service, *networkingv1.Ingress:
					deletions++
					options := (&client.DeleteOptions{}).ApplyOptions(opts)
					if options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != obj.GetUID() || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != obj.GetResourceVersion() {
						t.Error("owned network deletion lacks exact UID/resourceVersion preconditions")
					}
				}
				return c.Delete(ctx, obj, opts...)
			},
		}).Build()
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		if deletions != 2 {
			t.Errorf("got %d guarded network deletes; want both", deletions)
		}
		oneDeployment(t, kube)
	})
	for _, kind := range []string{"Service", "Ingress"} {
		for _, foreign := range []bool{false, true} {
			name := kind + " create race owned"
			if foreign {
				name = kind + " create race foreign"
			}
			t.Run(name, func(t *testing.T) {
				current, original, service, _ := baseline(t, kind == "Ingress")
				objects := []client.Object{oneDeployment(t, original)}
				if kind == "Ingress" {
					objects = append(objects, service)
				}
				raced, reread := false, false
				var racedObject client.Object
				resourceKind := func(object client.Object) string {
					switch object.(type) {
					case *corev1.Service:
						return "Service"
					case *networkingv1.Ingress:
						return "Ingress"
					}
					return ""
				}
				kube := builder(current).WithObjects(objects...).WithInterceptorFuncs(interceptor.Funcs{
					Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						if raced && resourceKind(obj) == kind && key.Name == racedObject.GetName() {
							reread = true
						}
						return c.Get(ctx, key, obj, opts...)
					},
					Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
						if resourceKind(obj) != kind || raced {
							return c.Create(ctx, obj, opts...)
						}
						racedObject = obj.DeepCopyObject().(client.Object)
						if foreign {
							racedObject.SetOwnerReferences(nil)
						}
						if err := c.Create(ctx, racedObject); err != nil {
							return err
						}
						raced = true
						resourceName, group := "services", ""
						if kind == "Ingress" {
							resourceName, group = "ingresses", "networking.k8s.io"
						}
						return apierrors.NewAlreadyExists(schema.GroupResource{Group: group, Resource: resourceName}, racedObject.GetName())
					},
				}).Build()
				err := reconcile(kube, current)
				if foreign && err == nil {
					t.Error("network create race adopted a foreign resource")
				}
				if !foreign && err != nil {
					t.Errorf("network create race failed for legitimately owned resource: %v", err)
				}
				if !raced || !reread {
					t.Error("network AlreadyExists did not trigger an ownership reread")
				}
				if foreign && racedObject != nil {
					actual := racedObject.DeepCopyObject().(client.Object)
					if err := kube.Get(ctx, client.ObjectKeyFromObject(racedObject), actual); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(racedObject, actual) {
						t.Error("foreign raced network resource changed")
					}
				}
			})
		}
	}
	t.Run("required manually deleted network resources are recreated", func(t *testing.T) {
		current, kube, service, ingress := baseline(t, true)
		if err := kube.Delete(ctx, service); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		checkService(t, kube, current)
		if err := kube.Delete(ctx, ingress); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		checkIngress(t, kube, current)
	})
}
