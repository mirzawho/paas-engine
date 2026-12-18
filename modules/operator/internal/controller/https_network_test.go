package controller

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestConvergeOwnedTraefikHTTPSRoutingAndRedirectLifecycle(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme, networkingv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}

	port := int32(8080)
	domain := "app.example.test"
	app := &paasv1alpha1.Application{
		TypeMeta:   metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"},
		ObjectMeta: metav1.ObjectMeta{Name: "https-example", Namespace: "tenant-a", UID: types.UID("https-example-uid"), Generation: 1},
		Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Port: &port, Domain: &domain,
			Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		},
	}
	const (
		className = "custom-edge"
		namespace = "tenant-a"
	)
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: className},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		Build()

	newReconciler := func(mode, httpEntry, httpsEntry, resolver string) *Reconciler {
		return &Reconciler{
			Client: kube, Scheme: scheme, IngressClassName: className,
			NetworkMode: mode, TraefikHTTPEntrypoint: httpEntry,
			TraefikHTTPSEntrypoint: httpsEntry, TraefikCertificateResolver: resolver,
		}
	}
	reconcile := func(r *Reconciler) error {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)})
		return err
	}
	base := applicationResourceName(app)
	getIngress := func(name string) *networkingv1.Ingress {
		t.Helper()
		var got networkingv1.Ingress
		if err := kube.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &got); err != nil {
			t.Fatalf("get Ingress %s: %v", name, err)
		}
		return &got
	}
	assertOwner := func(object client.Object) {
		t.Helper()
		owner := metav1.GetControllerOf(object)
		if object.GetNamespace() != namespace || owner == nil ||
			owner.APIVersion != paasv1alpha1.GroupVersion.String() ||
			owner.Kind != "Application" || owner.Name != app.Name || owner.UID != app.UID {
			t.Errorf("%T %s is not controlled by this Application UID and namespace", object, object.GetName())
		}
	}

	if err := reconcile(newReconciler("traefik-https", "outside", "inside-tls", "custom_resolver")); err != nil {
		t.Fatalf("initial HTTPS reconciliation failed: %v; cause: %v", err, errors.Unwrap(err))
	}

	var service corev1.Service
	serviceKey := client.ObjectKey{Namespace: namespace, Name: base}
	if err := kube.Get(ctx, serviceKey, &service); err != nil {
		t.Fatalf("get application Service: %v", err)
	}
	assertOwner(&service)
	const serversScheme = "traefik.ingress.kubernetes.io/service.serversscheme"
	if got := service.Annotations[serversScheme]; got != "http" {
		t.Errorf("HTTPS-mode Service upstream scheme=%q; want http for an HTTP application backend", got)
	}
	if service.Annotations == nil {
		service.Annotations = make(map[string]string)
	}
	service.Annotations["observer.example.test/note"] = "preserve"
	if err := kube.Update(ctx, &service); err != nil {
		t.Fatal(err)
	}

	secure := getIngress(base)
	assertOwner(secure)
	if len(secure.Spec.Rules) != 1 || secure.Spec.Rules[0].Host != domain {
		t.Errorf("secure Ingress rules=%#v; want host %q", secure.Spec.Rules, domain)
	}
	if len(secure.Spec.TLS) != 1 || !reflect.DeepEqual(secure.Spec.TLS[0].Hosts, []string{domain}) || secure.Spec.TLS[0].SecretName != "" {
		t.Errorf("secure Ingress TLS=%#v; want domain TLS without a SecretName", secure.Spec.TLS)
	}
	if got := secure.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"]; got != "inside-tls" {
		t.Errorf("secure router entrypoints=%q; want inside-tls", got)
	}
	if got := secure.Annotations["traefik.ingress.kubernetes.io/router.tls"]; got != "true" {
		t.Errorf("secure router TLS=%q; want true", got)
	}
	if got := secure.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"]; got != "custom_resolver" {
		t.Errorf("secure router resolver=%q; want custom_resolver", got)
	}

	redirect := getIngress(base + "-http")
	assertOwner(redirect)
	if len(redirect.Spec.TLS) != 0 || len(redirect.Spec.Rules) != 1 || redirect.Spec.Rules[0].Host != domain {
		t.Errorf("redirect Ingress must be HTTP-only for %q: %#v", domain, redirect.Spec)
	}
	wantMiddleware := namespace + "-" + base + "-redirect@kubernetescrd"
	if got := redirect.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"]; got != "outside" {
		t.Errorf("redirect router entrypoints=%q; want outside", got)
	}
	if got := redirect.Annotations["traefik.ingress.kubernetes.io/router.priority"]; got != "1" {
		t.Errorf("redirect router priority=%q; want 1", got)
	}
	if got := redirect.Annotations["traefik.ingress.kubernetes.io/router.middlewares"]; got != wantMiddleware {
		t.Errorf("redirect middleware=%q; want %q", got, wantMiddleware)
	}

	middleware := &unstructured.Unstructured{}
	middleware.SetAPIVersion("traefik.io/v1alpha1")
	middleware.SetKind("Middleware")
	middlewareKey := client.ObjectKey{Namespace: namespace, Name: base + "-redirect"}
	if err := kube.Get(ctx, middlewareKey, middleware); err != nil {
		t.Fatalf("get redirect Middleware: %v", err)
	}
	assertOwner(middleware)
	wantRedirect := map[string]any{"scheme": "https", "permanent": true, "port": "443"}
	if got, found, err := unstructured.NestedMap(middleware.Object, "spec", "redirectScheme"); err != nil || !found || !reflect.DeepEqual(got, wantRedirect) {
		t.Errorf("Middleware redirectScheme=%#v (found=%v, err=%v); want %#v", got, found, err, wantRedirect)
	}

	// A fresh reconciler must converge the same objects. Managed routing fields
	// are repaired while unrelated user metadata remains intact.
	if secure.Annotations == nil {
		secure.Annotations = make(map[string]string)
	}
	secure.Annotations["observer.example.test/note"] = "preserve"
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] = "false"
	secure.Spec.TLS = nil
	if err := kube.Update(ctx, secure); err != nil {
		t.Fatal(err)
	}
	middleware.Object["spec"] = map[string]any{"redirectScheme": map[string]any{
		"scheme": "http", "permanent": false, "port": "80",
	}}
	if err := kube.Update(ctx, middleware); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(newReconciler("traefik-https", "outside", "inside-tls", "custom_resolver")); err != nil {
		t.Fatalf("restart reconciliation failed: %v", err)
	}
	if err := kube.Get(ctx, serviceKey, &service); err != nil {
		t.Fatal(err)
	}
	if service.Annotations[serversScheme] != "http" || service.Annotations["observer.example.test/note"] != "preserve" {
		t.Errorf("Service HTTPS annotation repair lost managed value or unrelated metadata: %#v", service.Annotations)
	}
	secure = getIngress(base)
	if secure.Annotations["observer.example.test/note"] != "preserve" ||
		secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] != "true" ||
		len(secure.Spec.TLS) != 1 || !reflect.DeepEqual(secure.Spec.TLS[0].Hosts, []string{domain}) {
		t.Errorf("HTTPS repair lost unrelated metadata or failed to restore TLS: %#v", secure)
	}
	middleware = &unstructured.Unstructured{}
	middleware.SetAPIVersion("traefik.io/v1alpha1")
	middleware.SetKind("Middleware")
	if err := kube.Get(ctx, middlewareKey, middleware); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := unstructured.NestedMap(middleware.Object, "spec", "redirectScheme"); !reflect.DeepEqual(got, wantRedirect) {
		t.Errorf("redirect repair=%#v; want %#v", got, wantRedirect)
	}

	// Port 443 must still target an HTTP application upstream in HTTPS mode;
	// Traefik otherwise infers HTTPS from the Service port.
	updatedPort := int32(443)
	updatedDomain := "next.example.test"
	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Port, app.Spec.Domain = &updatedPort, &updatedDomain
	app.Generation++
	if err := kube.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(newReconciler("traefik-https", "public", "private", "another_resolver")); err != nil {
		t.Fatalf("updated HTTPS reconciliation failed: %v", err)
	}
	if err := kube.Get(ctx, serviceKey, &service); err != nil {
		t.Fatal(err)
	}
	if service.Annotations[serversScheme] != "http" || service.Annotations["observer.example.test/note"] != "preserve" {
		t.Errorf("port-443 Service did not retain the HTTP upstream override and unrelated metadata: %#v", service.Annotations)
	}
	secure = getIngress(base)
	if secure.Spec.Rules[0].Host != updatedDomain || len(secure.Spec.TLS) != 1 || !reflect.DeepEqual(secure.Spec.TLS[0].Hosts, []string{updatedDomain}) ||
		secure.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] != "private" ||
		secure.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] != "another_resolver" {
		t.Errorf("domain or custom HTTPS settings did not converge: %#v", secure)
	}
	redirect = getIngress(base + "-http")
	if redirect.Spec.Rules[0].Host != updatedDomain ||
		redirect.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] != "public" {
		t.Errorf("domain or custom HTTP entrypoint did not converge: %#v", redirect)
	}

	// Returning to HTTP restores the legacy route and removes only HTTPS-owned
	// resources/annotations; unrelated Service metadata remains.
	if err := kube.Delete(ctx, secure); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(newReconciler("http", "", "", "")); err != nil {
		t.Fatalf("HTTP-mode reconciliation failed: %v", err)
	}
	if err := kube.Get(ctx, serviceKey, &service); err != nil {
		t.Fatal(err)
	}
	if _, exists := service.Annotations[serversScheme]; exists {
		t.Errorf("HTTPS-only Service annotation survived HTTP mode: %#v", service.Annotations)
	}
	if service.Annotations["observer.example.test/note"] != "preserve" {
		t.Errorf("HTTP mode cleanup lost unrelated Service metadata: %#v", service.Annotations)
	}
	secure = getIngress(base)
	if len(secure.Spec.TLS) != 0 || secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] != "" ||
		secure.Annotations["traefik.ingress.kubernetes.io/router.middlewares"] != "" {
		t.Errorf("HTTP Ingress retained HTTPS TLS or middleware configuration: %#v", secure)
	}
	for _, name := range []string{base + "-http", base + "-redirect"} {
		object := &unstructured.Unstructured{}
		object.SetAPIVersion("traefik.io/v1alpha1")
		object.SetKind("Middleware")
		if err := kube.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, object); err == nil {
			t.Errorf("HTTP transition left HTTPS-owned Middleware %q", name)
		}
	}
	var httpIngresses networkingv1.IngressList
	if err := kube.List(ctx, &httpIngresses, client.InNamespace(namespace)); err != nil {
		t.Fatal(err)
	}
	if len(httpIngresses.Items) != 1 || httpIngresses.Items[0].Name != base {
		t.Errorf("HTTP transition should leave only the base Ingress, got %#v", httpIngresses.Items)
	}

}

func TestTraefikHTTPSRejectsIncompatibleIngressClassWithSanitizedDiagnostic(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme, networkingv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	port := int32(443)
	domain := "app.example.test"
	app := &paasv1alpha1.Application{
		ObjectMeta: metav1.ObjectMeta{Name: "wrong-class-example", Namespace: "tenant-b", UID: "wrong-class-app-uid", Generation: 1},
		Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Port: &port, Domain: &domain,
			Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		},
	}
	const className = "traefik"
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: className},
		Spec:       networkingv1.IngressClassSpec{Controller: "example.invalid/private-controller-marker"},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(app, class).
		WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{}).
		Build()
	r := &Reconciler{
		Client: kube, Scheme: scheme, IngressClassName: className,
		NetworkMode: "traefik-https", TraefikHTTPEntrypoint: "web",
		TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt",
	}
	_, reconcileErr := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)})
	if reconcileErr == nil {
		t.Fatal("HTTPS reconciliation accepted an IngressClass controlled by another implementation")
	}
	var observed paasv1alpha1.Application
	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), &observed); err != nil {
		t.Fatal(err)
	}
	var condition *metav1.Condition
	for i := range observed.Status.Conditions {
		if observed.Status.Conditions[i].Type == "Ready" {
			condition = &observed.Status.Conditions[i]
			break
		}
	}
	if condition == nil || condition.Status != metav1.ConditionFalse || condition.Reason != "ReconcileFailed" {
		t.Fatalf("Ready condition=%#v; want False/ReconcileFailed", condition)
	}
	const diagnostic = "Traefik HTTPS requires IngressClass controller traefik.io/ingress-controller"
	if condition.Message != diagnostic {
		t.Errorf("Ready diagnostic=%q; want fixed sanitized message %q", condition.Message, diagnostic)
	}
	if strings.Contains(condition.Message, "private-controller-marker") {
		t.Error("Ready condition disclosed the supplied controller identifier")
	}
}
