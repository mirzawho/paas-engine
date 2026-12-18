//go:build integration

package operator

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	authnv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/manager"
)

var httpsIdentityControllerSequence atomic.Uint64

// TestEnforceRenderedHTTPSRuntimePermissionsAndPreserveRoutingThroughManagerRestart
// uses the actual rendered package permissions and production Manager with a
// static test-only ServiceAccount identity against a fresh RBAC-enabled envtest
// API. It proves API/resource/authorization behavior, not Pods, garbage
// collection, packet routing, external TLS trust, or certificate issuance.
func TestEnforceRenderedHTTPSRuntimePermissionsAndPreserveRoutingThroughManagerRestart(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS must point to the approved local envtest assets")
	}
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal("resolve operator module root")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	kustomize := filepath.Join(moduleRoot, "bin", "kustomize-v5.8.3")
	build := exec.CommandContext(ctx, kustomize, "build", "config/default")
	build.Dir = moduleRoot
	kustomized, err := build.Output()
	if err != nil {
		t.Fatal("offline kustomize build of canonical default package failed")
	}
	render := exec.CommandContext(ctx, "go", "run", "./tools/package",
		"--image=registry.example/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"--namespaces=identity-a,identity-b",
		"--ingress-class=identity-edge",
		"--network-mode=traefik-https",
		"--traefik-http-entrypoint=plain",
		"--traefik-https-entrypoint=secure",
		"--traefik-certificate-resolver=resolver-fixture")
	render.Dir = moduleRoot
	render.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off")
	render.Stdin = strings.NewReader(string(kustomized))
	rendered, err := render.Output()
	if err != nil {
		t.Fatal("offline production package renderer failed")
	}

	objects, err := decodeRenderedObjects(rendered)
	if err != nil {
		t.Fatal("decode actual rendered package")
	}
	tokenPath := filepath.Join(t.TempDir(), "envtest-token-auth.csv")
	const token = "synthetic-envtest-runtime-token"
	if err := writeEnvtestTokenAuth(tokenPath, token); err != nil {
		t.Fatal("write test-only static token authentication mapping")
	}

	useExistingCluster := false
	environment := &envtest.Environment{
		UseExistingCluster: &useExistingCluster,
		WebhookInstallOptions: envtest.WebhookInstallOptions{
			Paths: []string{filepath.Join(moduleRoot, "config", "webhook")},
		},
	}
	environment.ControlPlane.GetAPIServer().Configure().
		Set("authorization-mode", "RBAC").
		Set("token-auth-file", tokenPath)
	cfg, err := environment.Start()
	if err != nil {
		t.Fatalf("fresh isolated RBAC envtest API startup failed (%T): %s", err, sanitizeIdentityDiagnostic(err.Error(), moduleRoot))
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated envtest API shutdown failed")
		}
	})
	cfg.Timeout = 10 * time.Second

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme,
		networkingv1.AddToScheme, apiextensionsv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal("register integration test API scheme")
		}
	}
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("create envtest administrator client")
	}
	for _, namespace := range []string{"paas-system", "identity-a", "identity-b", "identity-outside"} {
		if err := admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}); err != nil {
			t.Fatalf("prepare isolated fixture namespace %q: %v", namespace, err)
		}
	}

	applied, err := applyRenderedIdentityResources(ctx, admin, objects)
	if err != nil {
		t.Fatalf("apply selected resources from actual rendered package: %v", err)
	}
	if applied.serviceAccounts < 1 || applied.namespaceRoles < 2 ||
		applied.namespaceBindings < 2 || !applied.classRole || !applied.classBinding || !applied.applicationCRD {
		t.Fatalf("actual package permission inventory incomplete: %#v", applied)
	}
	if err := installTestMiddlewareCRD(ctx, admin); err != nil {
		t.Fatalf("install test-only Middleware API CRD: %v", err)
	}
	class := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "identity-edge"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	if err := admin.Create(ctx, class); err != nil {
		t.Fatal("create synthetic selected IngressClass")
	}
	otherClass := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "identity-unselected"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}
	if err := admin.Create(ctx, otherClass); err != nil {
		t.Fatal("create synthetic unselected IngressClass")
	}

	runtimeConfig := rest.CopyConfig(cfg)
	// Remove envtest's system-admin client certificate and any inherited auth
	// methods so the API sees only the static fixture ServiceAccount token.
	runtimeConfig.TLSClientConfig.CertData = nil
	runtimeConfig.TLSClientConfig.KeyData = nil
	runtimeConfig.TLSClientConfig.CertFile = ""
	runtimeConfig.TLSClientConfig.KeyFile = ""
	runtimeConfig.Username = ""
	runtimeConfig.Password = ""
	runtimeConfig.BearerToken = token
	runtimeConfig.BearerTokenFile = ""
	runtimeConfig.AuthProvider = nil
	runtimeConfig.ExecProvider = nil
	runtimeConfig.Impersonate = rest.ImpersonationConfig{}
	runtimeClient, err := client.New(runtimeConfig, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("create restricted runtime client")
	}
	runtimeKube, err := kubernetes.NewForConfig(runtimeConfig)
	if err != nil {
		t.Fatal("create restricted runtime Kubernetes client")
	}
	self, err := runtimeKube.AuthenticationV1().SelfSubjectReviews().Create(ctx, &authnv1.SelfSubjectReview{}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("runtime identity SelfSubjectReview failed: %v", err)
	}
	if self.Status.UserInfo.Username != "system:serviceaccount:paas-system:operator" {
		t.Fatalf("authenticated username=%q; want packaged operator ServiceAccount", self.Status.UserInfo.Username)
	}
	wantGroups := []string{"system:authenticated", "system:serviceaccounts", "system:serviceaccounts:paas-system"}
	for _, wanted := range wantGroups {
		if !contains(self.Status.UserInfo.Groups, wanted) {
			t.Errorf("authenticated ServiceAccount groups %#v omit %q", self.Status.UserInfo.Groups, wanted)
		}
	}

	if err := runtimeClient.Get(ctx, client.ObjectKeyFromObject(class), &networkingv1.IngressClass{}); err != nil {
		t.Fatalf("selected IngressClass get should be allowed: %v", err)
	}
	if err := runtimeClient.Get(ctx, client.ObjectKeyFromObject(otherClass), &networkingv1.IngressClass{}); !apierrors.IsForbidden(err) {
		t.Errorf("unselected IngressClass get=%v; want Forbidden", err)
	}
	if err := runtimeClient.List(ctx, &networkingv1.IngressClassList{}); !apierrors.IsForbidden(err) {
		t.Errorf("IngressClass list=%v; want Forbidden", err)
	}
	if watch, err := runtimeKube.NetworkingV1().IngressClasses().Watch(ctx, metav1.ListOptions{}); err == nil {
		watch.Stop()
		t.Error("IngressClass watch unexpectedly succeeded for runtime identity")
	} else if !apierrors.IsForbidden(err) {
		t.Errorf("IngressClass watch error=%v; want Forbidden", err)
	}
	if _, err := runtimeKube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "identity-runtime-created"}}, metav1.CreateOptions{}); !apierrors.IsForbidden(err) {
		t.Errorf("runtime Namespace create=%v; want Forbidden", err)
	}
	outside := identityTestApplication("outside", "identity-outside", 80, "outside.example.test")
	if err := runtimeClient.Create(ctx, outside); !apierrors.IsForbidden(err) {
		t.Errorf("out-of-scope Application create=%v; want Forbidden", err)
	}

	args := []string{
		"--namespaces=identity-a,identity-b",
		"--ingress-class=identity-edge",
		"--network-mode=traefik-https",
		"--traefik-http-entrypoint=plain",
		"--traefik-https-entrypoint=secure",
		"--traefik-certificate-resolver=resolver-fixture",
	}
	config, err := ParseConfig(args)
	if err != nil {
		t.Fatalf("production ParseConfig rejected actual renderer settings: %v", err)
	}
	serving := environment.WebhookInstallOptions
	config.CertDir = serving.LocalServingCertDir
	config.WebhookPort = serving.LocalServingPort
	config.HealthAddress = "0"

	firstManager, stopFirst := startIdentityManager(t, ctx, runtimeConfig, config)
	firstStopped := false
	t.Cleanup(func() {
		if !firstStopped {
			stopFirst()
			<-firstManager.done
		}
	})
	app := identityTestApplication("runtime-app", "identity-a", 80, "first.example.test")
	if err := admin.Create(ctx, app); err != nil {
		t.Fatalf("create valid in-scope Application through test administrator: %v", err)
	}
	firstBase := identityApplicationResourceName(app)
	waitForIdentityRouting(t, ctx, admin, app, firstBase, 80, "first.example.test", "plain", "secure", "resolver-fixture")

	// Stop one production Manager completely before applying drift and starting a
	// new Manager with a new controller name and changed runtime settings.
	stopFirst()
	select {
	case err := <-firstManager.done:
		firstStopped = true
		if err != nil {
			t.Fatalf("first production Manager shutdown failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("first production Manager did not stop before restart")
	}

	driftIdentityRouting(t, ctx, admin, app, firstBase)
	config.TraefikHTTPEntrypoint = "outside"
	config.TraefikHTTPSEntrypoint = "private"
	config.TraefikCertificateResolver = "resolver-next"
	secondManager, stopSecond := startIdentityManager(t, ctx, runtimeConfig, config)
	secondStopped := false
	t.Cleanup(func() {
		if !secondStopped {
			stopSecond()
			<-secondManager.done
		}
	})
	current := &paasv1alpha1.Application{}
	if err := admin.Get(ctx, client.ObjectKeyFromObject(app), current); err != nil {
		t.Fatal("get fresh Application before spec update")
	}
	newPort := int32(443)
	newDomain := "second.example.test"
	current.Spec.Port, current.Spec.Domain = &newPort, &newDomain
	if err := admin.Update(ctx, current); err != nil {
		t.Fatalf("update Application port/domain through test administrator: %v", err)
	}
	waitForIdentityRouting(t, ctx, admin, current, firstBase, 443, newDomain, "outside", "private", "resolver-next")
	assertIdentityDriftRepaired(t, ctx, admin, current, firstBase, newDomain)

	// Remove only route inputs through the authenticated API. A fresh object
	// version is fetched after status updates; the Service must remain because
	// the port remains set, and the shared IngressClass must be untouched.
	classBefore := &networkingv1.IngressClass{}
	if err := admin.Get(ctx, client.ObjectKeyFromObject(class), classBefore); err != nil {
		t.Fatal("read selected IngressClass before cleanup")
	}
	current = &paasv1alpha1.Application{}
	if err := admin.Get(ctx, client.ObjectKeyFromObject(app), current); err != nil {
		t.Fatal("get latest Application before domain removal")
	}
	current.Spec.Domain = nil
	if err := admin.Update(ctx, current); err != nil {
		t.Fatalf("remove Application domain through test administrator: %v", err)
	}
	waitForIdentityNetworkRemoval(t, ctx, admin, app, firstBase)
	classAfter := &networkingv1.IngressClass{}
	if err := admin.Get(ctx, client.ObjectKeyFromObject(class), classAfter); err != nil {
		t.Fatal("read selected IngressClass after cleanup")
	}
	if !reflect.DeepEqual(classBefore.Spec, classAfter.Spec) || !reflect.DeepEqual(classBefore.Annotations, classAfter.Annotations) {
		t.Error("Application network cleanup modified the shared IngressClass")
	}
	stopSecond()
	select {
	case err := <-secondManager.done:
		secondStopped = true
		if err != nil {
			t.Fatalf("second production Manager shutdown failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("second production Manager did not stop")
	}
}

type renderedIdentityInventory struct {
	serviceAccounts   int
	namespaceRoles    int
	namespaceBindings int
	classRole         bool
	classBinding      bool
	applicationCRD    bool
}

func decodeRenderedObjects(raw []byte) ([]*unstructured.Unstructured, error) {
	decoder := yaml.NewYAMLOrJSONDecoder(strings.NewReader(string(raw)), 4096)
	var objects []*unstructured.Unstructured
	for {
		object := map[string]any{}
		err := decoder.Decode(&object)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(object) == 0 {
			continue
		}
		objects = append(objects, &unstructured.Unstructured{Object: object})
	}
	if len(objects) == 0 {
		return nil, errors.New("renderer returned no resources")
	}
	return objects, nil
}

func applyRenderedIdentityResources(ctx context.Context, admin client.Client, objects []*unstructured.Unstructured) (renderedIdentityInventory, error) {
	var inventory renderedIdentityInventory
	for _, object := range objects {
		kind, name := object.GetKind(), object.GetName()
		switch kind {
		case "CustomResourceDefinition":
			if name != "applications.paas.mhmirzaei.ir" {
				continue
			}
			inventory.applicationCRD = true
		case "ServiceAccount":
			if object.GetNamespace() != "paas-system" || name != "operator" && name != "operator-bootstrap" {
				continue
			}
			inventory.serviceAccounts++
		case "Role":
			if name != "operator" && name != "operator-bootstrap" {
				continue
			}
			if object.GetNamespace() == "identity-a" || object.GetNamespace() == "identity-b" {
				inventory.namespaceRoles++
			}
		case "RoleBinding":
			if name != "operator" && name != "operator-bootstrap" {
				continue
			}
			if object.GetNamespace() == "identity-a" || object.GetNamespace() == "identity-b" {
				inventory.namespaceBindings++
			}
		case "ClusterRole":
			if name == "operator-ingress-class" {
				inventory.classRole = true
			}
			if name != "operator-bootstrap" && name != "operator-ingress-class" {
				continue
			}
		case "ClusterRoleBinding":
			if name == "operator-ingress-class" {
				inventory.classBinding = true
			}
			if name != "operator-bootstrap" && name != "operator-ingress-class" {
				continue
			}
		default:
			continue
		}
		if err := admin.Create(ctx, object); err != nil {
			return inventory, fmt.Errorf("create rendered %s %s: %w", kind, name, err)
		}
	}
	return inventory, nil
}

func writeEnvtestTokenAuth(path, token string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	if err := writer.Write([]string{
		token,
		"system:serviceaccount:paas-system:operator",
		"fixture-operator-uid",
		"system:serviceaccounts,system:serviceaccounts:paas-system,system:authenticated",
	}); err != nil {
		return err
	}
	writer.Flush()
	return writer.Error()
}

func installTestMiddlewareCRD(ctx context.Context, admin client.Client) error {
	preserve := true
	crd := &apiextensionsv1.CustomResourceDefinition{
		ObjectMeta: metav1.ObjectMeta{Name: "middlewares.traefik.io"},
		Spec: apiextensionsv1.CustomResourceDefinitionSpec{
			Group: "traefik.io",
			Names: apiextensionsv1.CustomResourceDefinitionNames{
				Plural: "middlewares", Singular: "middleware", Kind: "Middleware", ListKind: "MiddlewareList",
			},
			Scope: apiextensionsv1.NamespaceScoped,
			Versions: []apiextensionsv1.CustomResourceDefinitionVersion{{
				Name: "v1alpha1", Served: true, Storage: true,
				Schema: &apiextensionsv1.CustomResourceValidation{OpenAPIV3Schema: &apiextensionsv1.JSONSchemaProps{
					Type: "object",
					Properties: map[string]apiextensionsv1.JSONSchemaProps{
						"spec": {Type: "object", XPreserveUnknownFields: &preserve},
					},
				}},
			}},
		},
	}
	if err := admin.Create(ctx, crd); err != nil {
		return err
	}
	return wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 15*time.Second, true, func(ctx context.Context) (bool, error) {
		var current apiextensionsv1.CustomResourceDefinition
		if err := admin.Get(ctx, client.ObjectKeyFromObject(crd), &current); err != nil {
			return false, err
		}
		for _, condition := range current.Status.Conditions {
			if condition.Type == apiextensionsv1.Established && condition.Status == apiextensionsv1.ConditionTrue {
				return true, nil
			}
		}
		return false, nil
	})
}

func identityTestApplication(name, namespace string, port int32, domain string) *paasv1alpha1.Application {
	return &paasv1alpha1.Application{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: paasv1alpha1.ApplicationSpec{
			Image:     "nginx:latest",
			Port:      &port,
			Domain:    &domain,
			Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		},
	}
}

type runningIdentityManager struct {
	manager manager.Manager
	done    chan error
}

func startIdentityManager(t *testing.T, parent context.Context, kubeConfig *rest.Config, config Config) (runningIdentityManager, context.CancelFunc) {
	t.Helper()
	config.ControllerName = fmt.Sprintf("https-identity-%d", httpsIdentityControllerSequence.Add(1))
	instance, err := NewManager(kubeConfig, config)
	if err != nil {
		t.Fatalf("construct production Manager with runtime identity: %v", err)
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan error, 1)
	go func() { done <- instance.Start(ctx) }()
	if err := wait.PollUntilContextTimeout(parent, 50*time.Millisecond, 20*time.Second, true, func(context.Context) (bool, error) {
		select {
		case err := <-done:
			return false, fmt.Errorf("production Manager exited before webhook became ready: %w", err)
		default:
		}
		return instance.GetWebhookServer().StartedChecker()(nil) == nil, nil
	}); err != nil {
		cancel()
		t.Fatalf("production Manager/webhook startup failed: %v", err)
	}
	return runningIdentityManager{manager: instance, done: done}, cancel
}

func waitForIdentityRouting(t *testing.T, ctx context.Context, admin client.Client, app *paasv1alpha1.Application, base string, port int32, domain, httpEntry, httpsEntry, resolver string) {
	t.Helper()
	err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 30*time.Second, true, func(ctx context.Context) (bool, error) {
		var service corev1.Service
		if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, &service); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		var secure, redirect networkingv1.Ingress
		if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, &secure); err != nil {
			return false, err
		}
		if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-http"}, &redirect); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		middleware := &unstructured.Unstructured{}
		middleware.SetAPIVersion("traefik.io/v1alpha1")
		middleware.SetKind("Middleware")
		if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		if len(service.Spec.Ports) != 1 || service.Spec.Ports[0].Port != port ||
			service.Annotations["traefik.ingress.kubernetes.io/service.serversscheme"] != "http" {
			return false, nil
		}
		if len(secure.Spec.TLS) != 1 || !reflect.DeepEqual(secure.Spec.TLS[0].Hosts, []string{domain}) ||
			secure.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] != httpsEntry ||
			secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] != "true" ||
			secure.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] != resolver {
			return false, nil
		}
		if len(redirect.Spec.TLS) != 0 ||
			redirect.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] != httpEntry ||
			redirect.Annotations["traefik.ingress.kubernetes.io/router.middlewares"] != app.Namespace+"-"+base+"-redirect@kubernetescrd" ||
			redirect.Annotations["traefik.ingress.kubernetes.io/router.priority"] != "1" {
			return false, nil
		}
		wantRedirect := map[string]any{"scheme": "https", "permanent": true, "port": "443"}
		gotRedirect, found, err := unstructured.NestedMap(middleware.Object, "spec", "redirectScheme")
		if err != nil {
			return false, err
		}
		if !found || !reflect.DeepEqual(gotRedirect, wantRedirect) {
			return false, nil
		}
		var current paasv1alpha1.Application
		if err := admin.Get(ctx, client.ObjectKeyFromObject(app), &current); err != nil {
			return false, err
		}
		if current.Status.ObservedGeneration < current.Generation {
			return false, nil
		}
		if metav1.GetControllerOf(&secure) == nil || metav1.GetControllerOf(&secure).UID != current.UID ||
			metav1.GetControllerOf(&redirect) == nil || metav1.GetControllerOf(&redirect).UID != current.UID ||
			metav1.GetControllerOf(middleware) == nil || metav1.GetControllerOf(middleware).UID != current.UID {
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		t.Fatalf("runtime-identity Manager did not converge required HTTPS API resources: %v", err)
	}
}

func driftIdentityRouting(t *testing.T, ctx context.Context, admin client.Client, app *paasv1alpha1.Application, base string) {
	t.Helper()
	var secure networkingv1.Ingress
	key := client.ObjectKey{Namespace: app.Namespace, Name: base}
	if err := admin.Get(ctx, key, &secure); err != nil {
		t.Fatal("get secure Ingress before drift")
	}
	secure.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"stale.example.test"}}}
	if secure.Annotations == nil {
		secure.Annotations = map[string]string{}
	}
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] = "false"
	secure.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] = "stale"
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] = "stale"
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls.domains.0.main"] = "stale.example.test"
	secure.Annotations["traefik.ingress.kubernetes.io/router.tls.domains.0.sans"] = "stale.example.test"
	secure.Annotations["observer.example.test/note"] = "preserve"
	if err := admin.Update(ctx, &secure); err != nil {
		t.Fatal("drift secure Ingress")
	}
	var redirect networkingv1.Ingress
	if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-http"}, &redirect); err != nil {
		t.Fatal("get redirect Ingress before drift")
	}
	redirect.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"stale.example.test"}}}
	redirect.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] = "stale"
	redirect.Annotations["traefik.ingress.kubernetes.io/router.middlewares"] = "stale"
	redirect.Annotations["traefik.ingress.kubernetes.io/router.priority"] = "999"
	redirect.Annotations["observer.example.test/note"] = "preserve"
	if err := admin.Update(ctx, &redirect); err != nil {
		t.Fatal("drift redirect Ingress")
	}
	middleware := &unstructured.Unstructured{}
	middleware.SetAPIVersion("traefik.io/v1alpha1")
	middleware.SetKind("Middleware")
	middlewareKey := client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}
	if err := admin.Get(ctx, middlewareKey, middleware); err != nil {
		t.Fatal("get Middleware before drift")
	}
	if err := unstructured.SetNestedMap(middleware.Object, map[string]any{"scheme": "http", "permanent": false, "port": "80"}, "spec", "redirectScheme"); err != nil {
		t.Fatal("prepare Middleware drift")
	}
	middleware.SetAnnotations(map[string]string{"observer.example.test/note": "preserve"})
	if err := admin.Update(ctx, middleware); err != nil {
		t.Fatal("drift Middleware")
	}
}

func assertIdentityDriftRepaired(t *testing.T, ctx context.Context, admin client.Client, app *paasv1alpha1.Application, base, domain string) {
	t.Helper()
	var secure, redirect networkingv1.Ingress
	if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, &secure); err != nil {
		t.Fatal("get repaired secure Ingress")
	}
	if secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] != "true" {
		t.Errorf("secure Ingress router.tls=%q; want %q", secure.Annotations["traefik.ingress.kubernetes.io/router.tls"], "true")
	}
	if secure.Annotations["observer.example.test/note"] != "preserve" {
		t.Error("secure Ingress repair lost unrelated metadata")
	}
	for _, key := range []string{
		"traefik.ingress.kubernetes.io/router.tls.domains.0.main",
		"traefik.ingress.kubernetes.io/router.tls.domains.0.sans",
	} {
		if secure.Annotations[key] != "" {
			t.Errorf("secure Ingress repair retained stale indexed TLS domain %s", key)
		}
	}
	if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-http"}, &redirect); err != nil {
		t.Fatal("get repaired redirect Ingress")
	}
	if redirect.Annotations["observer.example.test/note"] != "preserve" ||
		redirect.Annotations["traefik.ingress.kubernetes.io/router.middlewares"] != app.Namespace+"-"+base+"-redirect@kubernetescrd" ||
		redirect.Annotations["traefik.ingress.kubernetes.io/router.priority"] != "1" ||
		len(redirect.Spec.TLS) != 0 {
		t.Error("redirect Ingress repair did not restore managed HTTP-only settings, exact Middleware reference, and unrelated metadata")
	}
	middleware := &unstructured.Unstructured{}
	middleware.SetAPIVersion("traefik.io/v1alpha1")
	middleware.SetKind("Middleware")
	if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware); err != nil {
		t.Fatal("get repaired Middleware")
	}
	if middleware.GetAnnotations()["observer.example.test/note"] != "preserve" {
		t.Errorf("Middleware repair lost unrelated annotation: got %q, want %q", middleware.GetAnnotations()["observer.example.test/note"], "preserve")
	}
	var current paasv1alpha1.Application
	if err := admin.Get(ctx, client.ObjectKeyFromObject(app), &current); err != nil {
		t.Fatal("read repaired Application")
	}
	if current.Spec.Domain == nil || *current.Spec.Domain != domain {
		t.Errorf("Application domain=%v; want %q", current.Spec.Domain, domain)
	}
}

func waitForIdentityNetworkRemoval(t *testing.T, ctx context.Context, admin client.Client, app *paasv1alpha1.Application, base string) {
	t.Helper()
	err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 30*time.Second, true, func(ctx context.Context) (bool, error) {
		var service corev1.Service
		if err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, &service); err != nil {
			return false, err
		}
		if len(service.Spec.Ports) != 1 || service.Spec.Ports[0].Port != 443 {
			return false, nil
		}
		for _, name := range []string{base, base + "-http"} {
			var ingress networkingv1.Ingress
			err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &ingress)
			if err == nil {
				return false, nil
			}
			if !apierrors.IsNotFound(err) {
				return false, err
			}
		}
		middleware := &unstructured.Unstructured{}
		middleware.SetAPIVersion("traefik.io/v1alpha1")
		middleware.SetKind("Middleware")
		err := admin.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware)
		if err == nil {
			return false, nil
		}
		if !apierrors.IsNotFound(err) {
			return false, err
		}
		return true, nil
	})
	if err != nil {
		t.Fatalf("domain removal did not retire owned routes while preserving Service: %v", err)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func identityApplicationResourceName(app *paasv1alpha1.Application) string {
	digest := sha256.Sum256([]byte(app.UID))
	return fmt.Sprintf("app-%x", digest[:16])
}

func sanitizeIdentityDiagnostic(message string, projectRoot string) string {
	message = strings.ReplaceAll(message, projectRoot, "<PROJECT_ROOT>")
	if temp := os.TempDir(); temp != "" {
		message = strings.ReplaceAll(message, temp, "<SYSTEM_TEMP>")
	}
	return message
}
