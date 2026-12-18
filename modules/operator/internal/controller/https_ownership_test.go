package controller

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

const (
	httpsOwnedScheme = "traefik.ingress.kubernetes.io/service.serversscheme"
)

func httpsTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme, networkingv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	return scheme
}

func httpsTestApplication(name, namespace string, uid types.UID, port *int32, domain *string) *paasv1alpha1.Application {
	return &paasv1alpha1.Application{
		TypeMeta: metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"},
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: namespace, UID: uid, Generation: 1,
		},
		Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Port: port, Domain: domain,
			Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		},
	}
}

func httpsTestReconciler(kube client.Client, scheme *runtime.Scheme, mode string) *Reconciler {
	return &Reconciler{
		Client: kube, Scheme: scheme, IngressClassName: "edge",
		NetworkMode: mode, TraefikHTTPEntrypoint: "web",
		TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt",
	}
}

func httpsReconcile(t *testing.T, r *Reconciler, app *paasv1alpha1.Application) error {
	t.Helper()
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)})
	return err
}

func httpsMiddleware(namespace, name string, owner metav1.OwnerReference) *unstructured.Unstructured {
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "traefik.io/v1alpha1",
		"kind":       "Middleware",
		"metadata": map[string]any{
			"name": name, "namespace": namespace,
			"ownerReferences": []any{map[string]any{
				"apiVersion": owner.APIVersion, "kind": owner.Kind, "name": owner.Name, "uid": string(owner.UID),
				"controller": true,
			}},
		},
		"spec": map[string]any{"redirectScheme": map[string]any{"scheme": "https", "permanent": true, "port": "443"}},
	}}
	return object
}

func httpsControllerOwner(app *paasv1alpha1.Application) metav1.OwnerReference {
	controller := true
	return metav1.OwnerReference{
		APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application",
		Name: app.Name, UID: app.UID, Controller: &controller,
	}
}

func httpsRedirectIngress(app *paasv1alpha1.Application, name string) *networkingv1.Ingress {
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: app.Namespace,
			OwnerReferences: []metav1.OwnerReference{httpsControllerOwner(app)},
			Annotations:     map[string]string{"unrelated.example.test/note": "preserve"},
		},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{{Host: "app.example.test"}},
		},
	}
}

func TestTraefikHTTPSApplicationsAreNamespaceAndUIDIsolated(t *testing.T) {
	ctx := context.Background()
	scheme := httpsTestScheme(t)
	port := int32(8080)
	domain := "same.example.test"
	left := httpsTestApplication("same-name", "tenant-left", "left-uid", &port, &domain)
	right := httpsTestApplication("same-name", "tenant-right", "right-uid", &port, &domain)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(left, right, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		Build()
	r := httpsTestReconciler(kube, scheme, "traefik-https")
	for _, app := range []*paasv1alpha1.Application{left, right} {
		if err := httpsReconcile(t, r, app); err != nil {
			t.Fatalf("reconcile %s/%s: %v", app.Namespace, app.Name, err)
		}
	}

	for _, app := range []*paasv1alpha1.Application{left, right} {
		base := applicationResourceName(app)
		for _, name := range []string{base, base + "-http"} {
			var got networkingv1.Ingress
			if err := kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &got); err != nil {
				t.Errorf("get %s/%s: %v", app.Namespace, name, err)
				continue
			}
			owner := metav1.GetControllerOf(&got)
			if owner == nil || owner.UID != app.UID || got.Namespace != app.Namespace {
				t.Errorf("Ingress %s/%s has cross-Application ownership: %#v", app.Namespace, name, got.OwnerReferences)
			}
		}
		middleware := &unstructured.Unstructured{}
		middleware.SetAPIVersion("traefik.io/v1alpha1")
		middleware.SetKind("Middleware")
		if err := kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware); err != nil {
			t.Errorf("get Middleware %s/%s: %v", app.Namespace, base+"-redirect", err)
			continue
		}
		owner := metav1.GetControllerOf(middleware)
		if owner == nil || owner.UID != app.UID || middleware.GetNamespace() != app.Namespace {
			t.Errorf("Middleware %s/%s has cross-Application ownership: %#v", app.Namespace, base+"-redirect", middleware.GetOwnerReferences())
		}
	}
	if applicationResourceName(left) == applicationResourceName(right) {
		t.Fatal("same-name Applications with different UIDs reused a resource name")
	}
}

func TestTraefikHTTPSRequiredAndExtraneousResourcesRejectForeignOwners(t *testing.T) {
	for _, kind := range []string{"redirect Ingress", "Middleware"} {
		for _, ownerState := range []string{"ownerless", "foreign UID", "old UID"} {
			for _, required := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/required=%t", kind, ownerState, required), func(t *testing.T) {
					ctx := context.Background()
					scheme := httpsTestScheme(t)
					port := int32(8080)
					domain := "app.example.test"
					if !required {
						port, domain = 0, ""
					}
					var p *int32
					var d *string
					if required {
						p, d = &port, &domain
					}
					app := httpsTestApplication("owner-check", "tenant-a", "current-uid", p, d)
					expectedName := applicationResourceName(app) + "-http"
					foreignOwner := httpsControllerOwner(app)
					switch ownerState {
					case "ownerless":
						foreignOwner = metav1.OwnerReference{}
					case "foreign UID":
						foreignOwner.Name, foreignOwner.UID = "other-app", "other-uid"
					case "old UID":
						foreignOwner.UID = "previous-uid"
					}
					var target client.Object
					if kind == "redirect Ingress" {
						ingress := httpsRedirectIngress(app, expectedName)
						ingress.OwnerReferences = nil
						if ownerState != "ownerless" {
							ingress.OwnerReferences = []metav1.OwnerReference{foreignOwner}
						}
						target = ingress
					} else {
						target = httpsMiddleware(app.Namespace, applicationResourceName(app)+"-redirect", foreignOwner)
						if ownerState == "ownerless" {
							target.SetOwnerReferences(nil)
						}
					}
					class := &networkingv1.IngressClass{
						ObjectMeta: metav1.ObjectMeta{Name: "edge"},
						Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
					}
					kube := fake.NewClientBuilder().WithScheme(scheme).
						WithObjects(app, class, target).
						WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
						Build()
					before := target.DeepCopyObject().(client.Object)
					if err := kube.Get(ctx, client.ObjectKeyFromObject(target), before); err != nil {
						t.Fatal(err)
					}
					err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "traefik-https"), app)
					if err == nil {
						t.Errorf("reconcile accepted %s with %s owner (required=%t)", kind, ownerState, required)
					}
					after := target.DeepCopyObject().(client.Object)
					if err := kube.Get(ctx, client.ObjectKeyFromObject(target), after); err != nil {
						t.Fatalf("conflicting resource was deleted: %v", err)
					}
					if !reflect.DeepEqual(before, after) {
						t.Errorf("conflicting resource was adopted or overwritten: before=%#v after=%#v", before, after)
					}
				})
			}
		}
	}
}

func TestTraefikHTTPSDeletesOwnedResourcesWithUIDAndResourceVersionPreconditions(t *testing.T) {
	scheme := httpsTestScheme(t)
	app := httpsTestApplication("cleanup", "tenant-a", "cleanup-uid", nil, nil)
	base := applicationResourceName(app)
	redirect := httpsRedirectIngress(app, base+"-http")
	redirect.UID, redirect.ResourceVersion = "redirect-uid", "17"
	middleware := httpsMiddleware(app.Namespace, base+"-redirect", httpsControllerOwner(app))
	middleware.SetUID("middleware-uid")
	middleware.SetResourceVersion("18")
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	deletes := 0
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class, redirect, middleware).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				switch obj.(type) {
				case *networkingv1.Ingress, *unstructured.Unstructured:
					deletes++
					options := (&client.DeleteOptions{}).ApplyOptions(opts)
					if options.Preconditions == nil ||
						options.Preconditions.UID == nil || *options.Preconditions.UID != obj.GetUID() ||
						options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != obj.GetResourceVersion() {
						t.Errorf("%T delete did not guard exact UID/resourceVersion", obj)
					}
				}
				return c.Delete(ctx, obj, opts...)
			},
		}).Build()
	if err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "traefik-https"), app); err != nil {
		t.Fatalf("cleanup reconcile: %v", err)
	}
	if deletes != 2 {
		t.Errorf("got %d guarded cleanup deletes; want redirect Ingress and Middleware", deletes)
	}
}

func TestTraefikHTTPSNoOpReconcileDoesNotRewriteNetworkResources(t *testing.T) {
	scheme := httpsTestScheme(t)
	port := int32(8080)
	domain := "app.example.test"
	app := httpsTestApplication("no-op", "tenant-a", "no-op-uid", &port, &domain)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	writes := 0
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				switch obj.(type) {
				case *corev1.Service, *networkingv1.Ingress, *unstructured.Unstructured:
					writes++
				}
				return c.Create(ctx, obj, opts...)
			},
			Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
				switch obj.(type) {
				case *corev1.Service, *networkingv1.Ingress, *unstructured.Unstructured:
					writes++
				}
				return c.Update(ctx, obj, opts...)
			},
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				switch obj.(type) {
				case *corev1.Service, *networkingv1.Ingress, *unstructured.Unstructured:
					writes++
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	r := httpsTestReconciler(kube, scheme, "traefik-https")
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}
	base := applicationResourceName(app)
	var service corev1.Service
	if err := kube.Get(context.Background(), client.ObjectKey{Namespace: app.Namespace, Name: base}, &service); err != nil {
		t.Fatalf("initial HTTPS Service missing: %v", err)
	}
	if service.Annotations[httpsOwnedScheme] != "http" {
		t.Errorf("initial HTTPS Service upstream scheme=%q; want http", service.Annotations[httpsOwnedScheme])
	}
	var secure networkingv1.Ingress
	if err := kube.Get(context.Background(), client.ObjectKey{Namespace: app.Namespace, Name: base}, &secure); err != nil {
		t.Fatalf("initial secure Ingress missing: %v", err)
	}
	if len(secure.Spec.TLS) != 1 || secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] != "true" {
		t.Errorf("initial secure Ingress lacks managed TLS configuration: %#v", secure)
	}
	var redirect networkingv1.Ingress
	if err := kube.Get(context.Background(), client.ObjectKey{Namespace: app.Namespace, Name: base + "-http"}, &redirect); err != nil {
		t.Fatalf("initial redirect Ingress missing: %v", err)
	}
	middleware := &unstructured.Unstructured{}
	middleware.SetAPIVersion("traefik.io/v1alpha1")
	middleware.SetKind("Middleware")
	if err := kube.Get(context.Background(), client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware); err != nil {
		t.Fatalf("initial redirect Middleware missing: %v", err)
	}
	writes = 0
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("repeat reconcile: %v", err)
	}
	if writes != 0 {
		t.Errorf("repeated reconcile wrote %d Service/Ingress/Middleware resources; want zero", writes)
	}
}

func TestTraefikHTTPSForbiddenMiddlewareLookupIsNotSwallowedDuringHTTPCleanup(t *testing.T) {
	scheme := httpsTestScheme(t)
	app := httpsTestApplication("forbidden-cleanup", "tenant-a", "forbidden-uid", nil, nil)
	base := applicationResourceName(app)
	// This intentionally leaves only the orphan Middleware: neither the base
	// Ingress nor redirect Ingress exists, so cleanup must not depend on them.
	middleware := httpsMiddleware(app.Namespace, base+"-redirect", httpsControllerOwner(app))
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	lookups := 0
	forbidden := apierrors.NewForbidden(schema.GroupResource{Group: "traefik.io", Resource: "middlewares"}, middleware.GetName(), fmt.Errorf("synthetic denied"))
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class, middleware).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*unstructured.Unstructured); ok {
					lookups++
					return forbidden
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}).Build()
	err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "http"), app)
	if lookups == 0 {
		t.Fatal("HTTP cleanup did not inspect the owned Middleware despite the HTTPS-to-HTTP transition")
	}
	if err == nil || !apierrors.IsForbidden(err) {
		t.Errorf("HTTP cleanup swallowed or obscured forbidden Middleware access: %v", err)
	}
}

func TestTraefikHTTPSForbiddenMiddlewareLookupIsNotSwallowedWhenRequired(t *testing.T) {
	scheme := httpsTestScheme(t)
	port := int32(443)
	domain := "app.example.test"
	app := httpsTestApplication("forbidden-required", "tenant-a", "required-uid", &port, &domain)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	forbidden := apierrors.NewForbidden(schema.GroupResource{Group: "traefik.io", Resource: "middlewares"}, applicationResourceName(app)+"-redirect", fmt.Errorf("synthetic denied"))
	lookups := 0
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*unstructured.Unstructured); ok {
					lookups++
					return forbidden
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}).Build()
	err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "traefik-https"), app)
	if lookups == 0 {
		t.Fatal("required HTTPS reconciliation did not attempt the Middleware API operation")
	}
	if err == nil || !apierrors.IsForbidden(err) {
		t.Errorf("required-resource reconciliation swallowed or obscured forbidden Middleware access: %v", err)
	}
}

func TestTraefikHTTPSHTTPModeToleratesMissingMiddlewareMappingWithoutCreatingNetworking(t *testing.T) {
	scheme := httpsTestScheme(t)
	app := httpsTestApplication("http-only", "tenant-a", "http-only-uid", nil, nil)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	middlewareCreates := 0
	missingMapping := &meta.NoKindMatchError{
		GroupKind:        schema.GroupKind{Group: "traefik.io", Kind: "Middleware"},
		SearchedVersions: []string{"v1alpha1"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*unstructured.Unstructured); ok {
					return missingMapping
				}
				return c.Get(ctx, key, obj, opts...)
			},
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, ok := obj.(*unstructured.Unstructured); ok {
					middlewareCreates++
				}
				return c.Create(ctx, obj, opts...)
			},
		}).Build()
	if err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "http"), app); err != nil {
		t.Fatalf("HTTP-only reconcile failed when Middleware API mapping was absent: %v", err)
	}
	if middlewareCreates != 0 {
		t.Errorf("HTTP-only reconcile created %d Middleware resources", middlewareCreates)
	}
	var services corev1.ServiceList
	if err := kube.List(context.Background(), &services, client.InNamespace(app.Namespace)); err != nil {
		t.Fatal(err)
	}
	var ingresses networkingv1.IngressList
	if err := kube.List(context.Background(), &ingresses, client.InNamespace(app.Namespace)); err != nil {
		t.Fatal(err)
	}
	if len(services.Items) != 0 || len(ingresses.Items) != 0 {
		t.Errorf("HTTP-only Application without network settings created resources: %d Services, %d Ingresses", len(services.Items), len(ingresses.Items))
	}
}

func TestTraefikHTTPSCreateRaceRereadsNewRoutingResources(t *testing.T) {
	for _, kind := range []string{"redirect Ingress", "Middleware"} {
		t.Run(kind, func(t *testing.T) {
			scheme := httpsTestScheme(t)
			port := int32(443)
			domain := "app.example.test"
			app := httpsTestApplication("create-race", "tenant-a", "race-uid", &port, &domain)
			base := applicationResourceName(app)
			racedKeyName := base + "-redirect"
			racedNamespace := app.Namespace
			if kind == "redirect Ingress" {
				racedKeyName = base + "-http"
			}
			class := &networkingv1.IngressClass{
				ObjectMeta: metav1.ObjectMeta{Name: "edge"},
				Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
			}
			raced, reread := false, false
			kindOf := func(object client.Object) string {
				switch value := object.(type) {
				case *networkingv1.Ingress:
					if value.Name == racedKeyName {
						return "redirect Ingress"
					}
				case *unstructured.Unstructured:
					if value.GetKind() == "Middleware" && value.GetName() == racedKeyName {
						return "Middleware"
					}
				}
				return ""
			}
			kube := fake.NewClientBuilder().WithScheme(scheme).
				WithObjects(app, class).
				WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
				WithInterceptorFuncs(interceptor.Funcs{
					Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						if raced && kindOf(obj) == kind && key.Namespace == racedNamespace && key.Name == racedKeyName {
							reread = true
						}
						return c.Get(ctx, key, obj, opts...)
					},
					Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
						if kindOf(obj) != kind || raced {
							return c.Create(ctx, obj, opts...)
						}
						if err := c.Create(ctx, obj, opts...); err != nil {
							return err
						}
						raced = true
						resource, group := "ingresses", "networking.k8s.io"
						if kind == "Middleware" {
							resource, group = "middlewares", "traefik.io"
						}
						return apierrors.NewAlreadyExists(schema.GroupResource{Group: group, Resource: resource}, obj.GetName())
					},
				}).Build()
			if err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "traefik-https"), app); err != nil {
				t.Fatalf("reconcile after %s create race: %v", kind, err)
			}
			if !raced || !reread {
				t.Errorf("%s AlreadyExists did not cause an ownership reread (raced=%t, reread=%t)", kind, raced, reread)
			}
		})
	}
}

func TestTraefikHTTPSHTTPPathClearsStaleManagedRouterAnnotations(t *testing.T) {
	ctx := context.Background()
	scheme := httpsTestScheme(t)
	port := int32(8080)
	domain := "app.example.test"
	app := httpsTestApplication("stale-router", "tenant-a", "stale-router-uid", &port, &domain)
	base := applicationResourceName(app)
	ingress := httpsRedirectIngress(app, base)
	ingress.Annotations["traefik.ingress.kubernetes.io/router.tls"] = "true"
	ingress.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] = "private-resolver-marker"
	ingress.Annotations["traefik.ingress.kubernetes.io/router.middlewares"] = "tenant-a/stale@kubernetescrd"
	ingress.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{domain}}}
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class, ingress).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		Build()
	if err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "http"), app); err != nil {
		t.Fatalf("HTTP reconciliation with stale router metadata: %v", err)
	}
	var got networkingv1.Ingress
	if err := kube.Get(ctx, client.ObjectKeyFromObject(ingress), &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"traefik.ingress.kubernetes.io/router.tls",
		"traefik.ingress.kubernetes.io/router.tls.certresolver",
		"traefik.ingress.kubernetes.io/router.middlewares",
	} {
		if value := got.Annotations[key]; value != "" {
			t.Errorf("HTTP path retained stale managed annotation %s=%q", key, value)
		}
	}
	if len(got.Spec.TLS) != 0 {
		t.Errorf("HTTP Ingress retained stale TLS spec: %#v", got.Spec.TLS)
	}
	if got.Annotations["unrelated.example.test/note"] != "preserve" {
		t.Error("repair of stale Traefik annotations lost unrelated metadata")
	}
}

func TestTraefikHTTPSDomainConvergenceClearsIndexedRouterTLSDomainOverrides(t *testing.T) {
	ctx := context.Background()
	scheme := httpsTestScheme(t)
	port := int32(8080)
	oldDomain := "older.example.test"
	domain := "current.example.test"
	app := httpsTestApplication("domain-override", "tenant-a", "domain-override-uid", &port, &oldDomain)
	base := applicationResourceName(app)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		Build()
	r := httpsTestReconciler(kube, scheme, "traefik-https")
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("initial HTTPS reconciliation: %v", err)
	}
	secure := &networkingv1.Ingress{}
	ingressKey := client.ObjectKey{Namespace: app.Namespace, Name: base}
	if err := kube.Get(ctx, ingressKey, secure); err != nil {
		t.Fatalf("get app-owned secure Ingress: %v", err)
	}
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls.domains.0.main"] = "stale-main.example.test"
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls.domains.0.sans"] = "stale-san.example.test"
	secure.Annotations["unrelated.example.test/note"] = "preserve"
	if err := kube.Update(ctx, secure); err != nil {
		t.Fatal(err)
	}
	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Domain = &domain
	app.Generation++
	if err := kube.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("changed HTTPS domain reconciliation: %v", err)
	}
	assert := func(mode string) {
		t.Helper()
		var got networkingv1.Ingress
		if err := kube.Get(ctx, ingressKey, &got); err != nil {
			t.Fatal(err)
		}
		if mode == "HTTPS" {
			if len(got.Spec.TLS) != 1 || !reflect.DeepEqual(got.Spec.TLS[0].Hosts, []string{domain}) {
				t.Errorf("HTTPS Ingress TLS hosts=%#v; spec.domain %q must be the sole host input", got.Spec.TLS, domain)
			}
		} else if len(got.Spec.TLS) != 0 {
			t.Errorf("HTTP Ingress retained TLS spec: %#v", got.Spec.TLS)
		}
		for _, key := range []string{
			"traefik.ingress.kubernetes.io/router.tls.domains.0.main",
			"traefik.ingress.kubernetes.io/router.tls.domains.0.sans",
		} {
			if value := got.Annotations[key]; value != "" {
				t.Errorf("%s Ingress retained stale certificate-domain override %s=%q", mode, key, value)
			}
		}
		if got.Annotations["unrelated.example.test/note"] != "preserve" {
			t.Errorf("%s Ingress lost unrelated metadata while repairing certificate domains", mode)
		}
	}
	assert("HTTPS")

	if err := httpsReconcile(t, httpsTestReconciler(kube, scheme, "http"), app); err != nil {
		t.Fatalf("HTTP mode transition: %v", err)
	}
	assert("HTTP")
}

func TestTraefikHTTPSDomainAndPortRemovalRetainServiceUntilPortIsRemoved(t *testing.T) {
	ctx := context.Background()
	scheme := httpsTestScheme(t)
	port := int32(8080)
	domain := "app.example.test"
	app := httpsTestApplication("network-removal", "tenant-a", "remove-uid", &port, &domain)
	base := applicationResourceName(app)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		Build()
	r := httpsTestReconciler(kube, scheme, "traefik-https")
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("initial HTTPS reconcile: %v", err)
	}

	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Domain = nil
	app.Generation++
	if err := kube.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("domain removal reconcile: %v", err)
	}
	var service corev1.Service
	serviceKey := client.ObjectKey{Namespace: app.Namespace, Name: base}
	if err := kube.Get(ctx, serviceKey, &service); err != nil {
		t.Errorf("domain removal deleted Service despite Port remaining: %v", err)
	}
	for _, key := range []client.ObjectKey{
		{Namespace: app.Namespace, Name: base},
		{Namespace: app.Namespace, Name: base + "-http"},
	} {
		var ingress networkingv1.Ingress
		if err := kube.Get(ctx, key, &ingress); err == nil {
			t.Errorf("domain removal retained route Ingress %s", key.Name)
		}
	}
	middleware := &unstructured.Unstructured{}
	middleware.SetAPIVersion("traefik.io/v1alpha1")
	middleware.SetKind("Middleware")
	if err := kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware); err == nil {
		t.Error("domain removal retained redirect Middleware")
	}

	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Port = nil
	app.Generation++
	if err := kube.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := httpsReconcile(t, r, app); err != nil {
		t.Fatalf("port removal reconcile: %v", err)
	}
	if err := kube.Get(ctx, serviceKey, &service); !apierrors.IsNotFound(err) {
		t.Errorf("port removal did not remove Service: %v", err)
	}
	var deployment appsv1.Deployment
	if err := kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, &deployment); err != nil {
		t.Errorf("network removal deleted the Application Deployment: %v", err)
	}
}
