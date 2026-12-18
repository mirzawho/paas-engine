//go:build traefikacceptance && traefikgcacceptance

package acceptance

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/bootstrap"
	"github.com/mirzawho/paas-engine/modules/operator/internal/operator"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"
)

const (
	gcDisposableOptIn = "PAAS_HTTPS_DISPOSABLE"
	gcApplicationName = "https-gc-primary"
	gcSecondAppName   = "https-gc-secondary"
	gcNamespace       = "https-gc-fixture"
	gcIngressClass    = "https-gc-edge"
	gcOperatorImage   = "registry.example/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	gcK3sImage        = "rancher/k3s@sha256:ca7f37d993d82ef0dcdcfecb2e0e2618ea541dbaffc620c8cedebe01a82acd0d"
)

// TestVerifyOwnedHTTPSResourcesAreGarbageCollectedByARealKubernetesController
// runs only in an explicitly disposable, local k3s control-plane-only
// container. It checks Kubernetes owner-reference garbage collection through
// the API; it does not assert workload readiness, traffic, TLS, or ACME.
func TestVerifyOwnedHTTPSResourcesAreGarbageCollectedByARealKubernetesController(t *testing.T) {
	if os.Getenv(gcDisposableOptIn) != "1" {
		t.Fatalf("set %s=1 only after Planner authorizes the bounded disposable fixture", gcDisposableOptIn)
	}
	deadline, ok := t.Deadline()
	if !ok {
		t.Fatal("Go test timeout is required to reserve fixture cleanup time")
	}
	budget, err := newFixtureBudget(time.Now(), deadline)
	if err != nil {
		t.Fatalf("fixture budget setup failed: %v", err)
	}
	defer budget.cancelRun()

	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatalf("fixture prerequisite Docker CLI lookup failed: %v", err)
	}
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("fixture source path setup failed: %v", err)
	}
	kustomize := filepath.Join(moduleRoot, "bin", "kustomize-v5.8.3")
	if _, err := gcCommand(budget.runCtx, fixtureCommandTimeout, "inspect cached pinned k3s image", docker,
		"image", "inspect", gcK3sImage); err != nil {
		t.Fatal(err)
	}

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatalf("fixture unique-name generation failed: %v", err)
	}
	containerName := "paas-https-gc-" + hex.EncodeToString(suffix[:])
	tempRoot, err := os.MkdirTemp("", "paas-https-gc-*")
	if err != nil {
		t.Fatalf("fixture temporary directory setup failed: %v", err)
	}
	cleanup := &fixtureCleanup{budget: budget, docker: docker, containerName: containerName, tempRoot: tempRoot}
	var kube client.Client
	var primary *paasv1alpha1.Application
	var primaryUID types.UID
	registerFixtureCleanupCallbacks(t.Cleanup, func() { cleanup.run(t) }, func() { cleanup.removeTempRoot(t) })
	t.Cleanup(func() {
		if primary != nil && kube != nil {
			ctx, cancel := budget.cleanupContext()
			defer cancel()
			gcDeleteApplicationAndVerify(t, ctx, kube, primary, primaryUID, false)
		}
	})

	if ids, err := dockerLines(budget.runCtx, fixtureCommandTimeout, docker,
		"container", "ls", "-aq", "--filter", "name=^/"+containerName+"$"); err != nil {
		t.Fatalf("fixture name availability check failed: %v", err)
	} else if len(ids) != 0 {
		t.Fatal("unique fixture container name is unavailable; no existing container was modified")
	}
	cleanup.containerAttempt = true
	if _, err := gcCommand(budget.runCtx, fixtureCommandTimeout, "start unique control-plane-only k3s container", docker,
		"run", "-d", "--pull=never", "--privileged", "--name", containerName,
		"-p", "127.0.0.1::6443/tcp",
		gcK3sImage, "server",
		"--disable-agent",
		"--disable=traefik,coredns,metrics-server,local-storage,servicelb",
		"--flannel-backend=none", "--disable-network-policy",
	); err != nil {
		t.Fatal(err)
	}
	idOutput, err := gcCommand(budget.runCtx, fixtureCommandTimeout, "inspect exact fixture container ID", docker,
		"inspect", "--format", "{{.Id}}", containerName)
	if err != nil {
		t.Fatal(err)
	}
	containerID := strings.TrimSpace(string(idOutput))
	if containerID == "" {
		t.Fatal("fixture stage inspect exact container ID returned an empty ID")
	}
	cleanup.containerID = containerID
	mountOutput, err := gcCommand(budget.runCtx, fixtureCommandTimeout, "capture exact fixture container mounts", docker,
		"inspect", "--format", "{{json .Mounts}}", containerID)
	if err != nil {
		t.Fatal(err)
	}
	var mounts []fixtureMount
	if err := json.Unmarshal(mountOutput, &mounts); err != nil {
		t.Fatalf("fixture stage decode exact container mount inventory failed: %v", err)
	}
	cleanup.volumes, cleanup.volumesCaptured = fixtureVolumeNames(mounts)
	if !cleanup.volumesCaptured {
		t.Fatal("fixture stage exact container volume inventory contains an unnamed volume")
	}
	apiPortOutput, err := gcCommand(budget.runCtx, fixtureCommandTimeout, "inspect isolated API port mapping", docker,
		"port", containerName, "6443/tcp")
	if err != nil {
		t.Fatal(err)
	}
	_, apiPort, err := net.SplitHostPort(strings.TrimSpace(string(apiPortOutput)))
	if err != nil || apiPort == "" {
		t.Fatalf("fixture stage parse API port mapping failed: %v", err)
	}
	waitForGCContainerKubeconfig(t, budget.runCtx, docker, containerName)
	rawConfig, err := gcCommand(budget.runCtx, fixtureCommandTimeout, "read isolated kubeconfig in memory", docker,
		"exec", containerName, "cat", "/etc/rancher/k3s/k3s.yaml")
	if err != nil {
		t.Fatal(err)
	}
	config, err := restConfigFromFixtureKubeconfig(rawConfig, apiPort)
	if err != nil {
		t.Fatalf("fixture stage configure isolated API client failed: %v", err)
	}
	config.Timeout = 10 * time.Second

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme,
		networkingv1.AddToScheme, apiextensionsv1.AddToScheme, admissionregistrationv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatalf("fixture client scheme setup failed: %v", err)
		}
	}
	admin, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatalf("fixture administrator client setup failed: %v", err)
	}
	kubeAPI, err := kubernetes.NewForConfig(config)
	if err != nil {
		t.Fatalf("fixture Kubernetes API client setup failed: %v", err)
	}
	waitForGCAPI(t, budget.runCtx, admin)
	if err := gcCreateNamespacesAndFixtures(budget.runCtx, admin); err != nil {
		t.Fatalf("fixture namespace and external-resource setup failed: %v", err)
	}

	rendered, err := gcRenderPackage(budget.runCtx, moduleRoot, kustomize)
	if err != nil {
		t.Fatal(err)
	}
	workloadConfigs, err := gcParseRenderedWorkloadArgs(rendered)
	if err != nil {
		t.Fatalf("fixture actual rendered workload configuration assertion failed: %v", err)
	}
	if err := gcApplyRuntimePackage(budget.runCtx, admin, rendered); err != nil {
		t.Fatalf("fixture rendered runtime package application failed: %v", err)
	}
	gcWaitForCRD(t, budget.runCtx, admin, "applications.paas.mhmirzaei.ir")
	if err := gcInstallMiddlewareCRD(budget.runCtx, admin); err != nil {
		t.Fatalf("fixture test-only Middleware CRD installation failed: %v", err)
	}
	gcWaitForCRD(t, budget.runCtx, admin, "middlewares.traefik.io")
	serviceAccount, err := kubeAPI.CoreV1().ServiceAccounts("paas-system").CreateToken(
		budget.runCtx, "operator", &authenticationv1.TokenRequest{}, metav1.CreateOptions{},
	)
	if err != nil {
		t.Fatalf("fixture runtime ServiceAccount TokenRequest failed: %v", err)
	}
	runtimeConfig := rest.CopyConfig(config)
	runtimeConfig.TLSClientConfig.CertData = nil
	runtimeConfig.TLSClientConfig.KeyData = nil
	runtimeConfig.TLSClientConfig.CertFile = ""
	runtimeConfig.TLSClientConfig.KeyFile = ""
	runtimeConfig.Username = ""
	runtimeConfig.Password = ""
	runtimeConfig.BearerToken = serviceAccount.Status.Token
	runtimeConfig.BearerTokenFile = ""
	runtimeConfig.AuthProvider = nil
	runtimeConfig.ExecProvider = nil
	runtimeConfig.Impersonate = rest.ImpersonationConfig{}
	runtimeAPI, err := kubernetes.NewForConfig(runtimeConfig)
	if err != nil {
		t.Fatalf("fixture restricted runtime Kubernetes API client setup failed: %v", err)
	}
	self, err := runtimeAPI.AuthenticationV1().SelfSubjectReviews().Create(
		budget.runCtx, &authenticationv1.SelfSubjectReview{}, metav1.CreateOptions{},
	)
	if err != nil {
		t.Fatalf("fixture runtime SelfSubjectReview failed: %v", err)
	}
	if self.Status.UserInfo.Username != "system:serviceaccount:paas-system:operator" {
		t.Fatalf("fixture authenticated username %q; want packaged operator ServiceAccount", self.Status.UserInfo.Username)
	}
	for _, group := range []string{"system:authenticated", "system:serviceaccounts", "system:serviceaccounts:paas-system"} {
		if !gcContains(self.Status.UserInfo.Groups, group) {
			t.Fatalf("fixture authenticated groups %#v omit %q", self.Status.UserInfo.Groups, group)
		}
	}
	if _, err := runtimeAPI.NetworkingV1().IngressClasses().Get(budget.runCtx, gcIngressClass, metav1.GetOptions{}); err != nil {
		t.Fatalf("fixture selected IngressClass get should be allowed: %v", err)
	}
	if _, err := runtimeAPI.NetworkingV1().IngressClasses().Get(budget.runCtx, "https-gc-unselected", metav1.GetOptions{}); !apierrors.IsForbidden(err) {
		t.Fatalf("fixture unselected IngressClass get=%v; want Forbidden", err)
	}
	if _, err := runtimeAPI.NetworkingV1().IngressClasses().List(budget.runCtx, metav1.ListOptions{}); !apierrors.IsForbidden(err) {
		t.Fatalf("fixture IngressClass list=%v; want Forbidden", err)
	}
	certDir := filepath.Join(tempRoot, "webhook")
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		t.Fatalf("fixture webhook certificate directory setup failed: %v", err)
	}
	writeCertificate(t, certDir, "tls.crt", "tls.key", "operator.test")
	healthPort := gcFreePort(t)
	webhookPort := gcFreePort(t)
	productionConfig := workloadConfigs["Deployment/operator"]
	productionConfig.CertDir = certDir
	productionConfig.WebhookPort, err = strconv.Atoi(webhookPort)
	if err != nil {
		t.Fatalf("fixture webhook port parse failed: %v", err)
	}
	productionConfig.HealthAddress = "127.0.0.1:" + healthPort
	productionConfig, _ = gcFixtureManagerConfigs(productionConfig, operator.Config{})
	instance, err := operator.NewManager(runtimeConfig, productionConfig)
	if err != nil {
		t.Fatalf("fixture production Manager construction failed: %v", err)
	}
	managerCtx, stop := budget.managerContext()
	cleanup.stopManager = stop
	done := make(chan error, 1)
	cleanup.managerDone = done
	go func() { done <- instance.Start(managerCtx) }()
	waitForGCManager(t, budget.runCtx, instance, done)

	primary = gcApplication(gcApplicationName, "primary.example.test")
	if err := admin.Create(budget.runCtx, primary); err != nil {
		t.Fatalf("fixture primary Application creation failed: %v", err)
	}
	primaryUID = primary.UID
	if err := gcWaitForOwnedResourceSet(t, budget.runCtx, admin, primary, true); err != nil {
		t.Fatalf("fixture primary owned-resource convergence failed: %v", err)
	}
	secondary := gcApplication(gcSecondAppName, "secondary.example.test")
	if err := admin.Create(budget.runCtx, secondary); err != nil {
		t.Fatalf("fixture secondary Application creation failed: %v", err)
	}
	if err := gcWaitForOwnedResourceSet(t, budget.runCtx, admin, secondary, true); err != nil {
		t.Fatalf("fixture secondary owned-resource convergence failed: %v", err)
	}
	preserved := gcSnapshotUnrelatedResources(t, budget.runCtx, admin, secondary)
	gcVerifyPrimaryPhase(t, budget.runCtx, admin, primary, primaryUID, gcPhaseBeforeDelete)
	gcVerifyUnrelatedResources(t, budget.runCtx, admin, secondary, preserved, gcPhaseBeforeDelete)
	gcDeleteApplicationAndVerify(t, budget.runCtx, admin, primary, primaryUID, true)
	gcVerifyUnrelatedResources(t, budget.runCtx, admin, secondary, preserved, gcPhaseAfterGC)

	// Restart the production Manager in HTTP mode and update only the surviving
	// Application to trigger retirement of its HTTPS-only extras.
	cleanup.stopManager()
	select {
	case managerErr := <-cleanup.managerDone:
		if managerErr != nil && !errors.Is(managerErr, context.Canceled) {
			t.Fatalf("fixture HTTPS Manager shutdown failed: %v", managerErr)
		}
	case <-budget.runCtx.Done():
		t.Fatalf("fixture HTTPS Manager shutdown timed out: %v", budget.runCtx.Err())
	}
	cleanup.stopManager, cleanup.managerDone = nil, nil
	secondaryCurrent := &paasv1alpha1.Application{}
	if err := admin.Get(budget.runCtx, client.ObjectKeyFromObject(secondary), secondaryCurrent); err != nil {
		t.Fatalf("fixture secondary Application read before HTTP-mode restart failed: %v", err)
	}
	newDomain := "secondary-http.example.test"
	secondaryCurrent.Spec.Domain = &newDomain
	if err := admin.Update(budget.runCtx, secondaryCurrent); err != nil {
		t.Fatalf("fixture secondary Application update before HTTP-mode restart failed: %v", err)
	}
	httpConfig, err := operator.ParseConfig([]string{
		"--namespaces=" + gcNamespace, "--ingress-class=" + gcIngressClass,
		"--network-mode=http",
	})
	if err != nil {
		t.Fatalf("fixture production HTTP-mode configuration failed: %v", err)
	}
	_, httpConfig = gcFixtureManagerConfigs(productionConfig, httpConfig)
	httpManager, err := operator.NewManager(runtimeConfig, httpConfig)
	if err != nil {
		t.Fatalf("fixture production HTTP-mode Manager construction failed: %v", err)
	}
	httpManagerCtx, stopHTTPManager := budget.managerContext()
	cleanup.stopManager = stopHTTPManager
	httpDone := make(chan error, 1)
	cleanup.managerDone = httpDone
	go func() { httpDone <- httpManager.Start(httpManagerCtx) }()
	waitForGCManager(t, budget.runCtx, httpManager, httpDone)
	gcWaitForHTTPModeCleanup(t, budget.runCtx, admin, secondaryCurrent)
	cleanup.stopManager()
	select {
	case managerErr := <-cleanup.managerDone:
		if managerErr != nil && !errors.Is(managerErr, context.Canceled) {
			t.Fatalf("fixture HTTP Manager shutdown failed: %v", managerErr)
		}
	case <-budget.runCtx.Done():
		t.Fatalf("fixture HTTP Manager shutdown timed out: %v", budget.runCtx.Err())
	}
	cleanup.stopManager, cleanup.managerDone = nil, nil

	// Invoke the production bootstrap logic with its separately rendered,
	// TokenRequest-authenticated ServiceAccount after resource/GC assertions.
	bootstrapToken, err := kubeAPI.CoreV1().ServiceAccounts("paas-system").CreateToken(
		budget.runCtx, "operator-bootstrap", &authenticationv1.TokenRequest{}, metav1.CreateOptions{},
	)
	if err != nil {
		t.Fatalf("fixture bootstrap ServiceAccount TokenRequest failed: %v", err)
	}
	bootstrapConfig := rest.CopyConfig(config)
	bootstrapConfig.TLSClientConfig.CertData = nil
	bootstrapConfig.TLSClientConfig.KeyData = nil
	bootstrapConfig.TLSClientConfig.CertFile = ""
	bootstrapConfig.TLSClientConfig.KeyFile = ""
	bootstrapConfig.Username = ""
	bootstrapConfig.Password = ""
	bootstrapConfig.BearerToken = bootstrapToken.Status.Token
	bootstrapConfig.BearerTokenFile = ""
	bootstrapConfig.AuthProvider = nil
	bootstrapConfig.ExecProvider = nil
	bootstrapConfig.Impersonate = rest.ImpersonationConfig{}
	bootstrapClient, err := client.New(bootstrapConfig, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatalf("fixture restricted bootstrap client setup failed: %v", err)
	}
	if err := bootstrap.Run(budget.runCtx, bootstrapClient, workloadConfigs["Job/operator-bootstrap"].Namespaces); err != nil {
		t.Fatalf("fixture production bootstrap logic with rendered bootstrap permissions failed: %v", err)
	}
	bootstrappedSecret := &corev1.Secret{}
	if err := admin.Get(budget.runCtx, client.ObjectKey{Namespace: "paas-system", Name: "operator-webhook-tls"}, bootstrappedSecret); err != nil {
		t.Fatalf("fixture production bootstrap TLS Secret verification failed: %v", err)
	}
	bootstrappedWebhook := &admissionregistrationv1.ValidatingWebhookConfiguration{}
	if err := admin.Get(budget.runCtx, client.ObjectKey{Name: "operator-validating-webhook"}, bootstrappedWebhook); err != nil {
		t.Fatalf("fixture production bootstrap webhook verification failed: %v", err)
	}
}

func gcCommand(parent context.Context, timeout time.Duration, stage, command string, args ...string) ([]byte, error) {
	ctx, cancel := withBoundedTimeout(parent, timeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, command, args...).CombinedOutput()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("fixture stage %q ended at deadline: %w", stage, ctx.Err())
	}
	if err == nil {
		return output, nil
	}
	code := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	}
	return nil, fmt.Errorf("fixture stage %q failed (exit code %d): %s", stage, code, strings.TrimSpace(string(output)))
}

func waitForGCContainerKubeconfig(t *testing.T, ctx context.Context, docker, name string) {
	t.Helper()
	var lastErr error
	err := waitUntil(ctx, 90*time.Second, func(ctx context.Context) bool {
		_, lastErr = gcCommand(ctx, 5*time.Second, "check isolated k3s kubeconfig readiness", docker,
			"exec", name, "test", "-s", "/etc/rancher/k3s/k3s.yaml")
		return lastErr == nil
	})
	if err != nil {
		t.Fatalf("fixture stage wait for isolated kubeconfig failed: %v; last check: %v", err, lastErr)
	}
}

func restConfigFromFixtureKubeconfig(raw []byte, apiPort string) (*rest.Config, error) {
	loaded, err := clientcmdLoadKubeconfig(raw)
	if err != nil {
		return nil, err
	}
	for _, cluster := range loaded.Clusters {
		cluster.Server = "https://127.0.0.1:" + apiPort
	}
	return clientcmdRESTConfig(loaded)
}

func waitForGCAPI(t *testing.T, ctx context.Context, kube client.Client) {
	t.Helper()
	var lastErr error
	err := waitUntil(ctx, 90*time.Second, func(ctx context.Context) bool {
		list := &corev1.NamespaceList{}
		lastErr = kube.List(ctx, list)
		return lastErr == nil
	})
	if err != nil {
		t.Fatalf("fixture stage wait for isolated Kubernetes API failed: %v; last API error: %v", err, lastErr)
	}
}

func gcInstallMiddlewareCRD(ctx context.Context, kube client.Client) error {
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
	return kube.Create(ctx, crd)
}

func gcWaitForCRD(t *testing.T, ctx context.Context, kube client.Client, name string) {
	t.Helper()
	var lastErr error
	err := waitUntil(ctx, 30*time.Second, func(ctx context.Context) bool {
		crd := &apiextensionsv1.CustomResourceDefinition{}
		lastErr = kube.Get(ctx, client.ObjectKey{Name: name}, crd)
		if lastErr != nil {
			return false
		}
		for _, condition := range crd.Status.Conditions {
			if condition.Type == apiextensionsv1.Established && condition.Status == apiextensionsv1.ConditionTrue {
				return true
			}
		}
		return false
	})
	if err != nil {
		t.Fatalf("fixture stage wait for CRD %q establishment failed: %v; last API error: %v", name, err, lastErr)
	}
}

func gcCreateNamespacesAndFixtures(ctx context.Context, kube client.Client) error {
	if err := kube.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "paas-system"}}); err != nil {
		return fmt.Errorf("create packaged runtime namespace: %w", err)
	}
	if err := kube.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: gcNamespace}}); err != nil {
		return fmt.Errorf("create test namespace: %w", err)
	}
	if err := kube.Create(ctx, &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: gcIngressClass},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}); err != nil {
		return fmt.Errorf("create unrelated shared IngressClass: %w", err)
	}
	if err := kube.Create(ctx, &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "https-gc-unselected"},
		Spec:       networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"},
	}); err != nil {
		return fmt.Errorf("create non-selected IngressClass: %w", err)
	}
	if err := kube.Create(ctx, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: gcNamespace, Name: "unrelated-gc-secret"},
		Type:       corev1.SecretTypeOpaque, Data: map[string][]byte{"fixture": []byte("synthetic")},
	}); err != nil {
		return fmt.Errorf("create unrelated Secret: %w", err)
	}
	return kube.Create(ctx, &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Namespace: gcNamespace, Name: "unrelated-gc-route"},
		Spec:       networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{{Host: "unrelated.example.test"}}},
	})
}

func gcRenderPackage(ctx context.Context, moduleRoot, kustomize string) ([]byte, error) {
	raw, err := gcCommandDir(ctx, fixtureCommandTimeout, "build canonical default package with kustomize", moduleRoot, kustomize, "build", "config/default")
	if err != nil {
		return nil, err
	}
	render := exec.CommandContext(ctx, "go", "run", "./tools/package",
		"--image="+gcOperatorImage, "--namespaces="+gcNamespace,
		"--ingress-class="+gcIngressClass, "--network-mode=traefik-https",
		"--traefik-http-entrypoint=plain", "--traefik-https-entrypoint=secure",
		"--traefik-certificate-resolver=resolver-fixture")
	render.Dir = moduleRoot
	render.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off")
	render.Stdin = bytes.NewReader(raw)
	out, err := render.CombinedOutput()
	if err == nil {
		return out, nil
	}
	var exitErr *exec.ExitError
	code := -1
	reason := ""
	if errors.As(err, &exitErr) {
		code, reason = exitErr.ExitCode(), strings.TrimSpace(string(out))
	} else {
		reason = err.Error()
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("fixture stage canonical package renderer ended at deadline: %w; diagnostic: %s", ctx.Err(), gcSanitizeDiagnostic(reason, moduleRoot))
	}
	return nil, fmt.Errorf("fixture stage canonical package renderer failed (exit code %d): %s", code, gcSanitizeDiagnostic(reason, moduleRoot))
}

func gcCommandDir(parent context.Context, timeout time.Duration, stage, dir, command string, args ...string) ([]byte, error) {
	ctx, cancel := withBoundedTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("fixture stage %q ended at deadline: %w; diagnostic: %s", stage, ctx.Err(), gcSanitizeDiagnostic(string(output), dir))
	}
	if err == nil {
		return output, nil
	}
	code := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	}
	return nil, fmt.Errorf("fixture stage %q failed (exit code %d): %s", stage, code, gcSanitizeDiagnostic(string(output), dir))
}

func gcSanitizeDiagnostic(message, projectRoot string) string {
	message = strings.ReplaceAll(message, projectRoot, "<PROJECT_ROOT>")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		message = strings.ReplaceAll(message, home, "<HOME>")
	}
	if temp := os.TempDir(); temp != "" {
		message = strings.ReplaceAll(message, temp, "<SYSTEM_TEMP>")
	}
	return strings.TrimSpace(message)
}

func gcApplyRuntimePackage(ctx context.Context, kube client.Client, rendered []byte) error {
	objects, err := decodeGCObjects(rendered)
	if err != nil {
		return fmt.Errorf("decode rendered package: %w", err)
	}
	required := map[string]bool{
		"CustomResourceDefinition/applications.paas.mhmirzaei.ir": false,
		"ServiceAccount/paas-system/operator":                     false,
		"ServiceAccount/paas-system/operator-bootstrap":           false,
		"Role/paas-system/operator-bootstrap":                     false,
		"RoleBinding/paas-system/operator-bootstrap":              false,
		"ClusterRole/operator-bootstrap":                          false,
		"ClusterRoleBinding/operator-bootstrap":                   false,
		"Role/" + gcNamespace + "/operator":                       false,
		"RoleBinding/" + gcNamespace + "/operator":                false,
		"ClusterRole/operator-ingress-class":                      false,
		"ClusterRoleBinding/operator-ingress-class":               false,
	}
	for _, object := range objects {
		key := object.GetKind() + "/" + object.GetNamespace() + "/" + object.GetName()
		if object.GetKind() == "CustomResourceDefinition" || object.GetNamespace() == "" {
			key = object.GetKind() + "/" + object.GetName()
		}
		if _, selected := required[key]; !selected {
			continue
		}
		if object.GetKind() == "CustomResourceDefinition" {
			if err := kube.Create(ctx, object); err != nil {
				return fmt.Errorf("create rendered %s %s: %w", object.GetKind(), object.GetName(), err)
			}
			required[key] = true
			continue
		}
		if err := kube.Create(ctx, object); err != nil {
			return fmt.Errorf("create rendered %s %s: %w", object.GetKind(), object.GetName(), err)
		}
		required[key] = true
	}
	for key, found := range required {
		if !found {
			return fmt.Errorf("actual rendered package omitted required runtime resource %s", key)
		}
	}
	return nil
}

func gcParseRenderedWorkloadArgs(rendered []byte) (map[string]operator.Config, error) {
	objects, err := decodeGCObjects(rendered)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{"Job/operator-bootstrap": false, "Deployment/operator": false}
	configs := make(map[string]operator.Config, len(seen))
	for _, object := range objects {
		key := object.GetKind() + "/" + object.GetName()
		if _, relevant := seen[key]; !relevant {
			continue
		}
		containers, found, err := unstructured.NestedSlice(object.Object, "spec", "template", "spec", "containers")
		if err != nil || !found || len(containers) != 1 {
			return nil, fmt.Errorf("%s container list missing or malformed: %v", key, err)
		}
		container, ok := containers[0].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s container is malformed", key)
		}
		args := stringSlice(container["args"])
		if args == nil {
			return nil, fmt.Errorf("%s container args missing or malformed", key)
		}
		config, err := operator.ParseConfig(args)
		if err != nil {
			return nil, fmt.Errorf("production ParseConfig rejected %s args: %w", key, err)
		}
		if len(config.Namespaces) != 1 || config.Namespaces[0] != gcNamespace ||
			config.IngressClassName != gcIngressClass ||
			config.NetworkMode != "traefik-https" ||
			config.TraefikHTTPEntrypoint != "plain" ||
			config.TraefikHTTPSEntrypoint != "secure" ||
			config.TraefikCertificateResolver != "resolver-fixture" {
			return nil, fmt.Errorf("%s parsed settings do not match the HTTPS fixture contract: %#v", key, config)
		}
		if key == "Job/operator-bootstrap" && !config.BootstrapOnly {
			return nil, errors.New("rendered bootstrap Job arguments did not enable bootstrap-only mode")
		}
		if key == "Deployment/operator" && config.BootstrapOnly {
			return nil, errors.New("rendered runtime Deployment arguments unexpectedly enable bootstrap-only mode")
		}
		configs[key] = config
		seen[key] = true
	}
	for key, found := range seen {
		if !found {
			return nil, fmt.Errorf("actual rendered package omitted %s", key)
		}
	}
	return configs, nil
}

func stringSlice(raw any) []string {
	values, ok := raw.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil
		}
		result = append(result, text)
	}
	return result
}

func decodeGCObjects(raw []byte) ([]*unstructured.Unstructured, error) {
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(raw), 4096)
	var result []*unstructured.Unstructured
	for {
		object := map[string]any{}
		err := decoder.Decode(&object)
		if errors.Is(err, io.EOF) {
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		if len(object) > 0 {
			result = append(result, &unstructured.Unstructured{Object: object})
		}
	}
}

func gcApplication(name, domain string) *paasv1alpha1.Application {
	port := int32(8080)
	return &paasv1alpha1.Application{
		ObjectMeta: metav1.ObjectMeta{Namespace: gcNamespace, Name: name},
		Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Port: &port, Domain: &domain,
			Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		},
	}
}

func waitForGCManager(t *testing.T, ctx context.Context, instance manager.Manager, done chan error) {
	t.Helper()
	err := waitUntil(ctx, 30*time.Second, func(context.Context) bool {
		select {
		case err := <-done:
			done <- err
			if err != nil {
				t.Errorf("fixture production Manager exited before readiness: %v", err)
			} else {
				t.Error("fixture production Manager stopped before readiness")
			}
			return false
		default:
		}
		return instance.GetWebhookServer().StartedChecker()(nil) == nil
	})
	if err != nil {
		t.Fatalf("fixture production Manager readiness failed: %v", err)
	}
}

type gcOwnedInventory struct {
	service    *corev1.Service
	secure     *networkingv1.Ingress
	redirect   *networkingv1.Ingress
	middleware *unstructured.Unstructured
}

type gcResourceIdentity struct {
	kind      string
	namespace string
	name      string
	uid       types.UID
}

type gcPhase string

const (
	gcPhaseBeforeDelete gcPhase = "before-delete"
	gcPhaseAfterGC      gcPhase = "after-gc"
)

func gcOwnedResourcesAbsent(inventory gcOwnedInventory) bool {
	return inventory.service == nil &&
		inventory.secure == nil &&
		inventory.redirect == nil &&
		inventory.middleware == nil
}

func gcFixtureManagerConfigs(httpsConfig, httpConfig operator.Config) (operator.Config, operator.Config) {
	httpsConfig.ControllerName = "https-gc-fixture-https"
	httpConfig.ControllerName = "https-gc-fixture-http"
	httpConfig.CertDir = httpsConfig.CertDir
	httpConfig.WebhookPort = httpsConfig.WebhookPort
	httpConfig.HealthAddress = httpsConfig.HealthAddress
	return httpsConfig, httpConfig
}

func TestGCFixtureManagerConfigsUseDistinctNamesAndPreserveHTTPSettings(t *testing.T) {
	httpsConfig := operator.Config{
		Namespaces: []string{gcNamespace}, IngressClassName: gcIngressClass,
		NetworkMode: "traefik-https", TraefikHTTPEntrypoint: "plain",
		TraefikHTTPSEntrypoint: "secure", TraefikCertificateResolver: "resolver-fixture",
		CertDir: "/fixture/certs", WebhookPort: 19443, HealthAddress: "127.0.0.1:18081",
	}
	httpConfig, err := operator.ParseConfig([]string{
		"--namespaces=" + gcNamespace, "--ingress-class=" + gcIngressClass,
		"--network-mode=http",
	})
	if err != nil {
		t.Fatalf("parse HTTP-mode fixture config: %v", err)
	}
	httpsConfig, httpConfig = gcFixtureManagerConfigs(httpsConfig, httpConfig)
	if httpsConfig.ControllerName == "" || httpConfig.ControllerName == "" ||
		httpsConfig.ControllerName == httpConfig.ControllerName {
		t.Fatalf("fixture Manager controller names are not distinct and non-empty: HTTPS=%q HTTP=%q",
			httpsConfig.ControllerName, httpConfig.ControllerName)
	}
	if httpConfig.CertDir != httpsConfig.CertDir ||
		httpConfig.WebhookPort != httpsConfig.WebhookPort ||
		httpConfig.HealthAddress != httpsConfig.HealthAddress {
		t.Fatalf("HTTP-mode Manager serving settings were not retained: HTTPS=%+v HTTP=%+v",
			httpsConfig, httpConfig)
	}
	if strings.Join(httpConfig.Namespaces, ",") != gcNamespace ||
		httpConfig.IngressClassName != gcIngressClass {
		t.Fatalf("HTTP-mode Manager scope changed: namespaces=%v ingress-class=%q",
			httpConfig.Namespaces, httpConfig.IngressClassName)
	}
	if httpConfig.NetworkMode != "http" ||
		httpConfig.TraefikHTTPEntrypoint != "web" ||
		httpConfig.TraefikHTTPSEntrypoint != "websecure" ||
		httpConfig.TraefikCertificateResolver != "letsencrypt" {
		t.Fatalf("HTTP-mode production defaults changed: %+v", httpConfig)
	}
}

func gcOwnedResourceIdentities(inventory gcOwnedInventory) []gcResourceIdentity {
	identities := make([]gcResourceIdentity, 0, 4)
	if inventory.service != nil {
		identities = append(identities, gcResourceIdentity{"service", inventory.service.Namespace, inventory.service.Name, inventory.service.UID})
	}
	if inventory.secure != nil {
		identities = append(identities, gcResourceIdentity{"ingress", inventory.secure.Namespace, inventory.secure.Name, inventory.secure.UID})
	}
	if inventory.redirect != nil {
		identities = append(identities, gcResourceIdentity{"ingress", inventory.redirect.Namespace, inventory.redirect.Name, inventory.redirect.UID})
	}
	if inventory.middleware != nil {
		identities = append(identities, gcResourceIdentity{"middleware", inventory.middleware.GetNamespace(), inventory.middleware.GetName(), inventory.middleware.GetUID()})
	}
	return identities
}

func gcValidatePrimaryPhase(app *paasv1alpha1.Application, inventory gcOwnedInventory, phase gcPhase) error {
	if phase == gcPhaseAfterGC {
		if !gcOwnedResourcesAbsent(inventory) {
			return errors.New("Application-owned resources remain after GC")
		}
		return nil
	}
	if phase != gcPhaseBeforeDelete {
		return fmt.Errorf("unknown Application ownership phase %q", phase)
	}
	validate := func(kind string, object metav1.Object) error {
		if object.GetUID() == "" || !gcValidOwner(object, app) {
			return fmt.Errorf("owned %s has invalid UID/controller reference before Application deletion", kind)
		}
		return nil
	}
	if inventory.service == nil {
		return errors.New("owned Service is absent before Application deletion")
	}
	if err := validate("Service", inventory.service); err != nil {
		return err
	}
	if inventory.secure == nil {
		return errors.New("owned secure Ingress is absent before Application deletion")
	}
	if err := validate("secure Ingress", inventory.secure); err != nil {
		return err
	}
	if inventory.redirect == nil {
		return errors.New("owned redirect Ingress is absent before Application deletion")
	}
	if err := validate("redirect Ingress", inventory.redirect); err != nil {
		return err
	}
	if inventory.middleware == nil {
		return errors.New("owned Middleware is absent before Application deletion")
	}
	if err := validate("Middleware", inventory.middleware); err != nil {
		return err
	}
	return nil
}

func gcVerifyPrimaryPhase(t *testing.T, ctx context.Context, kube client.Client, app *paasv1alpha1.Application, uid types.UID, phase gcPhase) {
	t.Helper()
	current := &paasv1alpha1.Application{}
	err := kube.Get(ctx, client.ObjectKeyFromObject(app), current)
	if phase == gcPhaseBeforeDelete {
		if err != nil {
			t.Fatalf("Application GET before delete failed: %v", err)
		}
		if current.UID != uid {
			t.Fatalf("Application UID before delete changed: got %q want %q", current.UID, uid)
		}
	} else if phase == gcPhaseAfterGC {
		if !apierrors.IsNotFound(err) {
			t.Fatalf("Application GET after GC returned %v; want NotFound", err)
		}
	} else {
		t.Fatalf("unknown Application ownership phase %q", phase)
	}
	inventory, err := gcReadOwnedResources(ctx, kube, app)
	if err != nil {
		t.Fatalf("Application-owned resource LIST during %s failed: %v", phase, err)
	}
	if err := gcValidatePrimaryPhase(current, inventory, phase); err != nil {
		t.Fatalf("Application ownership assertion for phase %s failed: %v", phase, err)
	}
}

func TestGCPrimaryResourcePhaseRequiresPresenceBeforeDeleteAndAbsenceAfterGC(t *testing.T) {
	app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "primary", UID: "app-uid"}}
	present := gcOwnedInventory{
		service:  &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "app-base", UID: "service-uid", OwnerReferences: []metav1.OwnerReference{gcOwnerReference(app)}}},
		secure:   &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "app-base", UID: "secure-uid", OwnerReferences: []metav1.OwnerReference{gcOwnerReference(app)}}},
		redirect: &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "app-base-http", UID: "redirect-uid", OwnerReferences: []metav1.OwnerReference{gcOwnerReference(app)}}},
		middleware: &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{
			"namespace": "fixture", "name": "app-base-redirect", "uid": "middleware-uid",
			"ownerReferences": []any{map[string]any{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "name": "primary", "uid": "app-uid", "controller": true}},
		}}},
	}
	absent := gcOwnedInventory{}
	for _, test := range []struct {
		name      string
		phase     gcPhase
		inventory gcOwnedInventory
		wantErr   bool
	}{
		{name: "primary resources present before delete is valid", phase: gcPhaseBeforeDelete, inventory: present},
		{name: "primary resources absent before delete is invalid", phase: gcPhaseBeforeDelete, inventory: absent, wantErr: true},
		{name: "primary resources absent after GC is valid", phase: gcPhaseAfterGC, inventory: absent},
		{name: "primary resources present after GC is invalid", phase: gcPhaseAfterGC, inventory: present, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := gcValidatePrimaryPhase(app, test.inventory, test.phase)
			if (err != nil) != test.wantErr {
				t.Fatalf("gcValidatePrimaryPhase(%s) error=%v, wantErr=%t", test.phase, err, test.wantErr)
			}
		})
	}
	for _, test := range []struct {
		name   string
		mutate func(*gcOwnedInventory)
	}{
		{name: "Service remains", mutate: func(in *gcOwnedInventory) { in.service = present.service }},
		{name: "secure Ingress remains", mutate: func(in *gcOwnedInventory) { in.secure = present.secure }},
		{name: "redirect Ingress remains", mutate: func(in *gcOwnedInventory) { in.redirect = present.redirect }},
		{name: "Middleware remains", mutate: func(in *gcOwnedInventory) { in.middleware = present.middleware }},
	} {
		t.Run("post-GC "+test.name, func(t *testing.T) {
			residual := absent
			test.mutate(&residual)
			if err := gcValidatePrimaryPhase(app, residual, gcPhaseAfterGC); err == nil {
				t.Fatal("post-GC phase accepted a remaining owned resource")
			}
		})
	}
}

func gcOwnerReference(app *paasv1alpha1.Application) metav1.OwnerReference {
	controller := true
	return metav1.OwnerReference{APIVersion: "paas.mhmirzaei.ir/v1alpha1", Kind: "Application", Name: app.Name, UID: app.UID, Controller: &controller}
}

func gcExactResourceGone(ctx context.Context, kube client.Client, identity gcResourceIdentity) (bool, error) {
	object := gcObjectForKind(identity.kind)
	err := kube.Get(ctx, client.ObjectKey{Namespace: identity.namespace, Name: identity.name}, object)
	if err != nil {
		return gcResourceGetResult(identity, "", err)
	}
	return gcResourceGetResult(identity, object.GetUID(), nil)
}

func TestGCOwnedResourcesAbsentRequiresEveryTypedFieldToBeNil(t *testing.T) {
	tests := []struct {
		name      string
		inventory gcOwnedInventory
		want      bool
	}{
		{name: "all absent", want: true},
		{name: "Service remains", inventory: gcOwnedInventory{service: &corev1.Service{}}, want: false},
		{name: "secure Ingress remains", inventory: gcOwnedInventory{secure: &networkingv1.Ingress{}}, want: false},
		{name: "redirect Ingress remains", inventory: gcOwnedInventory{redirect: &networkingv1.Ingress{}}, want: false},
		{name: "Middleware remains", inventory: gcOwnedInventory{middleware: &unstructured.Unstructured{}}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := gcOwnedResourcesAbsent(test.inventory); got != test.want {
				t.Errorf("gcOwnedResourcesAbsent()=%t, want %t", got, test.want)
			}
		})
	}
}

func TestGCResourceIdentitySeparatesSameNameKindsAndDetectsReplacement(t *testing.T) {
	inventory := gcOwnedInventory{
		service:    &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "app-same", UID: "service-uid"}},
		secure:     &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "app-same", UID: "secure-uid"}},
		redirect:   &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "fixture", Name: "app-same-http", UID: "redirect-uid"}},
		middleware: &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"namespace": "fixture", "name": "app-same-redirect", "uid": "middleware-uid"}}},
	}
	identities := gcOwnedResourceIdentities(inventory)
	if len(identities) != 4 {
		t.Fatalf("gcOwnedResourceIdentities() returned %d tuples, want 4: %#v", len(identities), identities)
	}
	if identities[0].kind != "service" || identities[0].name != "app-same" ||
		identities[1].kind != "ingress" || identities[1].name != "app-same" ||
		identities[0].uid == identities[1].uid {
		t.Fatalf("same-basename Service and secure Ingress were not retained as distinct identities: %#v", identities[:2])
	}
	if gone, err := gcResourceGetResult(identities[0], types.UID("service-uid"), nil); err != nil || gone {
		t.Fatalf("present original Service result=(%t,%v), want (false,nil)", gone, err)
	}
	if gone, err := gcResourceGetResult(identities[1], types.UID("secure-uid"), nil); err != nil || gone {
		t.Fatalf("present original secure Ingress result=(%t,%v), want (false,nil)", gone, err)
	}
	if gone, err := gcResourceGetResult(identities[0], types.UID("replacement-uid"), nil); gone || err == nil {
		t.Fatalf("replacement Service result=(%t,%v), want an error", gone, err)
	}
	if gone, err := gcResourceGetResult(identities[0], "", apierrors.NewNotFound(schema.GroupResource{Resource: "services"}, identities[0].name)); !gone || err != nil {
		t.Fatalf("absent original Service result=(%t,%v), want (true,nil)", gone, err)
	}
}

func gcResourceGetResult(identity gcResourceIdentity, currentUID types.UID, getErr error) (bool, error) {
	if apierrors.IsNotFound(getErr) {
		return true, nil
	}
	if getErr != nil {
		return false, getErr
	}
	if currentUID != identity.uid {
		return false, fmt.Errorf("replacement for %s %s/%s has UID %q; observed original UID %q",
			identity.kind, identity.namespace, identity.name, currentUID, identity.uid)
	}
	return false, nil
}

func gcReadOwnedResources(ctx context.Context, kube client.Client, app *paasv1alpha1.Application) (gcOwnedInventory, error) {
	var inventory gcOwnedInventory
	services := &corev1.ServiceList{}
	if err := kube.List(ctx, services, client.InNamespace(app.Namespace)); err != nil {
		return inventory, fmt.Errorf("list Services: %w", err)
	}
	ingresses := &networkingv1.IngressList{}
	if err := kube.List(ctx, ingresses, client.InNamespace(app.Namespace)); err != nil {
		return inventory, fmt.Errorf("list Ingresses: %w", err)
	}
	middlewares := &unstructured.UnstructuredList{}
	middlewares.SetGroupVersionKind(schema.GroupVersionKind{Group: "traefik.io", Version: "v1alpha1", Kind: "MiddlewareList"})
	if err := kube.List(ctx, middlewares, client.InNamespace(app.Namespace)); err != nil {
		return inventory, fmt.Errorf("list Middlewares: %w", err)
	}
	for i := range services.Items {
		item := &services.Items[i]
		if fixtureControlledBy(item, app) {
			inventory.service = item.DeepCopy()
		}
	}
	for i := range ingresses.Items {
		item := &ingresses.Items[i]
		if !fixtureControlledBy(item, app) {
			continue
		}
		if item.Name == applicationResourceNameForGC(app) {
			inventory.secure = item.DeepCopy()
		}
		if strings.HasSuffix(item.Name, "-http") {
			inventory.redirect = item.DeepCopy()
		}
	}
	for i := range middlewares.Items {
		item := &middlewares.Items[i]
		if fixtureControlledBy(item, app) {
			inventory.middleware = item.DeepCopy()
		}
	}
	return inventory, nil
}

func applicationResourceNameForGC(app *paasv1alpha1.Application) string {
	digest := sha256.Sum256([]byte(app.UID))
	return fmt.Sprintf("app-%x", digest[:16])
}

func gcWaitForOwnedResourceSet(t *testing.T, ctx context.Context, kube client.Client, app *paasv1alpha1.Application, want bool) error {
	t.Helper()
	var lastErr error
	var last gcOwnedInventory
	err := waitUntil(ctx, 75*time.Second, func(ctx context.Context) bool {
		last, lastErr = gcReadOwnedResources(ctx, kube, app)
		if lastErr != nil {
			return false
		}
		complete := last.service != nil && last.secure != nil && last.redirect != nil && last.middleware != nil
		if want {
			return complete && gcValidOwner(last.service, app) && gcValidOwner(last.secure, app) &&
				gcValidOwner(last.redirect, app) && gcValidOwner(last.middleware, app)
		}
		return gcOwnedResourcesAbsent(last)
	})
	if err != nil {
		return fmt.Errorf("wait for owned-resource set wantPresent=%t: %w; last API query error=%v", want, err, lastErr)
	}
	if want {
		for kind, object := range map[string]metav1.Object{
			"Service": last.service, "secure Ingress": last.secure,
			"redirect Ingress": last.redirect, "Middleware": last.middleware,
		} {
			if object.GetUID() == "" {
				return fmt.Errorf("owned %s has no API-assigned UID", kind)
			}
		}
	}
	return nil
}

func gcValidOwner(object metav1.Object, app *paasv1alpha1.Application) bool {
	ref := metav1.GetControllerOf(object)
	return ref != nil && ref.Kind == "Application" && ref.Name == app.Name &&
		ref.UID == app.UID && object.GetNamespace() == app.Namespace
}

func gcContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func gcWaitForHTTPModeCleanup(t *testing.T, ctx context.Context, kube client.Client, app *paasv1alpha1.Application) {
	t.Helper()
	base := applicationResourceNameForGC(app)
	var lastErr error
	err := waitUntil(ctx, 45*time.Second, func(ctx context.Context) bool {
		service := &corev1.Service{}
		if lastErr = kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, service); lastErr != nil {
			return false
		}
		secure := &networkingv1.Ingress{}
		if lastErr = kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base}, secure); lastErr != nil {
			return false
		}
		redirect := &networkingv1.Ingress{}
		redirectErr := kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-http"}, redirect)
		if redirectErr == nil {
			return false
		}
		if !apierrors.IsNotFound(redirectErr) {
			lastErr = redirectErr
			return false
		}
		middleware := &unstructured.Unstructured{}
		middleware.SetAPIVersion("traefik.io/v1alpha1")
		middleware.SetKind("Middleware")
		middlewareErr := kube.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: base + "-redirect"}, middleware)
		if middlewareErr == nil {
			return false
		}
		if !apierrors.IsNotFound(middlewareErr) {
			lastErr = middlewareErr
			return false
		}
		current := &paasv1alpha1.Application{}
		if lastErr = kube.Get(ctx, client.ObjectKeyFromObject(app), current); lastErr != nil {
			return false
		}
		if current.Spec.Domain == nil || *current.Spec.Domain != "secondary-http.example.test" ||
			!gcValidOwner(service, current) || !gcValidOwner(secure, current) ||
			len(secure.Spec.TLS) != 0 ||
			secure.Annotations["traefik.ingress.kubernetes.io/router.tls"] != "" ||
			secure.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] != "" {
			return false
		}
		return true
	})
	if err != nil {
		t.Fatalf("fixture HTTP-mode stale HTTPS-resource cleanup failed: %v; last API error: %v", err, lastErr)
	}
}

func gcDeleteApplicationAndVerify(t *testing.T, ctx context.Context, kube client.Client, app *paasv1alpha1.Application, uid types.UID, requireResources bool) {
	t.Helper()
	current := &paasv1alpha1.Application{}
	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), current); err != nil {
		if apierrors.IsNotFound(err) && !requireResources {
			return
		}
		if !requireResources {
			t.Errorf("fixture cleanup initial Application GET failed: %v", err)
			return
		}
		t.Fatalf("fixture GC initial Application GET failed; no GC success inferred: %v", err)
	}
	if current.UID != uid {
		if !requireResources {
			t.Errorf("fixture cleanup refusing Application with changed UID: got %q want %q", current.UID, uid)
			return
		}
		t.Fatalf("fixture GC refusing Application with changed UID: got %q want %q", current.UID, uid)
	}
	if !requireResources {
		if err := kube.Delete(ctx, current, client.Preconditions{UID: &uid}); err != nil && !apierrors.IsNotFound(err) {
			t.Errorf("fixture cleanup Application delete failed: %v", err)
			return
		}
		err := waitUntil(ctx, 30*time.Second, func(ctx context.Context) bool {
			latest := &paasv1alpha1.Application{}
			err := kube.Get(ctx, client.ObjectKeyFromObject(app), latest)
			if apierrors.IsNotFound(err) {
				return true
			}
			if err != nil {
				t.Errorf("fixture cleanup Application verification GET failed: %v", err)
				return false
			}
			return false
		})
		if err != nil {
			t.Errorf("fixture cleanup Application deletion did not complete: %v", err)
		}
		return
	}
	before, err := gcReadOwnedResources(ctx, kube, current)
	if err != nil {
		t.Fatalf("fixture GC initial owned-resource LIST failed: %v", err)
	}
	if err := gcValidatePrimaryPhase(current, before, gcPhaseBeforeDelete); err != nil {
		t.Fatalf("fixture GC pre-delete ownership precondition failed: %v", err)
	}
	expected := gcOwnedResourceIdentities(before)
	if len(expected) != 4 {
		t.Fatalf("fixture GC captured %d exact resource identities; want 4", len(expected))
	}
	if err := kube.Delete(ctx, current, client.Preconditions{UID: &uid}); err != nil {
		t.Fatalf("fixture GC Application delete with UID precondition failed: %v", err)
	}
	err = waitUntil(ctx, 90*time.Second, func(ctx context.Context) bool {
		latest := &paasv1alpha1.Application{}
		getErr := kube.Get(ctx, client.ObjectKeyFromObject(app), latest)
		if getErr == nil {
			return false
		}
		if !apierrors.IsNotFound(getErr) {
			t.Fatalf("fixture GC Application verification GET failed: %v", getErr)
		}
		inventory, listErr := gcReadOwnedResources(ctx, kube, app)
		if listErr != nil {
			t.Fatalf("fixture GC owned-resource verification LIST failed: %v", listErr)
		}
		if !gcOwnedResourcesAbsent(inventory) {
			return false
		}
		if err := gcValidatePrimaryPhase(app, inventory, gcPhaseAfterGC); err != nil {
			t.Fatalf("fixture GC post-delete ownership assertion failed: %v", err)
		}
		for _, identity := range expected {
			gone, getErr := gcExactResourceGone(ctx, kube, identity)
			if getErr != nil {
				t.Fatalf("fixture GC exact %s GET failed: %v", identity.kind, getErr)
			}
			if !gone {
				return false
			}
		}
		return true
	})
	if err != nil {
		t.Fatalf("fixture GC wait failed: %v", err)
	}
	t.Log("real Kubernetes API garbage collector removed the UID-owned Service, secure Ingress, redirect Ingress, and Middleware")
}

func gcObjectForKind(kind string) client.Object {
	switch kind {
	case "service":
		return &corev1.Service{}
	case "ingress":
		return &networkingv1.Ingress{}
	default:
		object := &unstructured.Unstructured{}
		object.SetAPIVersion("traefik.io/v1alpha1")
		object.SetKind("Middleware")
		return object
	}
}

type gcPreservationSnapshot struct {
	selectedClass  types.UID
	otherClass     types.UID
	secret         types.UID
	foreignRoute   types.UID
	foreignUnowned bool
	secondary      []gcResourceIdentity
}

func gcSnapshotUnrelatedResources(t *testing.T, ctx context.Context, kube client.Client, secondary *paasv1alpha1.Application) gcPreservationSnapshot {
	t.Helper()
	result, err := gcReadPreservationSnapshot(ctx, kube, secondary)
	if err != nil {
		t.Fatalf("fixture pre-delete preservation snapshot failed: %v", err)
	}
	return result
}

func gcReadPreservationSnapshot(ctx context.Context, kube client.Client, secondary *paasv1alpha1.Application) (gcPreservationSnapshot, error) {
	var result gcPreservationSnapshot
	class := &networkingv1.IngressClass{}
	if err := kube.Get(ctx, client.ObjectKey{Name: gcIngressClass}, class); err != nil {
		return result, fmt.Errorf("get selected shared IngressClass: %w", err)
	}
	result.selectedClass = class.UID
	class = &networkingv1.IngressClass{}
	if err := kube.Get(ctx, client.ObjectKey{Name: "https-gc-unselected"}, class); err != nil {
		return result, fmt.Errorf("get unselected IngressClass: %w", err)
	}
	result.otherClass = class.UID
	secret := &corev1.Secret{}
	if err := kube.Get(ctx, client.ObjectKey{Namespace: gcNamespace, Name: "unrelated-gc-secret"}, secret); err != nil {
		return result, fmt.Errorf("get unrelated Secret: %w", err)
	}
	result.secret = secret.UID
	foreign := &networkingv1.Ingress{}
	if err := kube.Get(ctx, client.ObjectKey{Namespace: gcNamespace, Name: "unrelated-gc-route"}, foreign); err != nil {
		return result, fmt.Errorf("get foreign Ingress: %w", err)
	}
	result.foreignRoute = foreign.UID
	result.foreignUnowned = metav1.GetControllerOf(foreign) == nil
	inventory, err := gcReadOwnedResources(ctx, kube, secondary)
	if err != nil {
		return result, fmt.Errorf("list secondary Application-owned resources: %w", err)
	}
	result.secondary = gcOwnedResourceIdentities(inventory)
	if len(result.secondary) != 4 {
		return result, fmt.Errorf("secondary Application has %d owned-resource identities, want 4", len(result.secondary))
	}
	return result, nil
}

func gcVerifyUnrelatedResources(t *testing.T, ctx context.Context, kube client.Client, surviving *paasv1alpha1.Application, want gcPreservationSnapshot, phase gcPhase) {
	t.Helper()
	got, err := gcReadPreservationSnapshot(ctx, kube, surviving)
	if err != nil {
		t.Fatalf("fixture %s preservation API reads failed: %v", phase, err)
	}
	if err := gcValidatePreservedResources(got, want, phase); err != nil {
		t.Fatalf("fixture %s resource-preservation assertion failed: %v", phase, err)
	}
}

func gcValidatePreservedResources(got, want gcPreservationSnapshot, phase gcPhase) error {
	if phase != gcPhaseBeforeDelete && phase != gcPhaseAfterGC {
		return fmt.Errorf("unknown preservation phase %q", phase)
	}
	if want.selectedClass == "" || got.selectedClass != want.selectedClass {
		return fmt.Errorf("%s: selected shared IngressClass UID got %q, want %q", phase, got.selectedClass, want.selectedClass)
	}
	if want.otherClass == "" || got.otherClass != want.otherClass {
		return fmt.Errorf("%s: unselected IngressClass UID got %q, want %q", phase, got.otherClass, want.otherClass)
	}
	if want.secret == "" || got.secret != want.secret {
		return fmt.Errorf("%s: unrelated Secret UID got %q, want %q", phase, got.secret, want.secret)
	}
	if want.foreignRoute == "" || got.foreignRoute != want.foreignRoute ||
		!want.foreignUnowned || !got.foreignUnowned {
		return fmt.Errorf("%s: foreign Ingress identity/owner status changed", phase)
	}
	if len(want.secondary) != 4 || len(got.secondary) != len(want.secondary) {
		return fmt.Errorf("%s: surviving Application resource identity count got %d, want %d", phase, len(got.secondary), len(want.secondary))
	}
	for i := range want.secondary {
		if got.secondary[i] != want.secondary[i] {
			return fmt.Errorf("%s: surviving Application resource identity %d got %#v, want %#v", phase, i, got.secondary[i], want.secondary[i])
		}
	}
	return nil
}

func TestGCPreservationAssertionsRejectSharedOrSecondaryLossInBothPhases(t *testing.T) {
	want := gcPreservationSnapshot{
		selectedClass:  "selected-class-uid",
		otherClass:     "other-class-uid",
		secret:         "secret-uid",
		foreignRoute:   "foreign-ingress-uid",
		foreignUnowned: true,
		secondary: []gcResourceIdentity{
			{kind: "service", namespace: "fixture", name: "app-secondary", uid: "secondary-service"},
			{kind: "ingress", namespace: "fixture", name: "app-secondary", uid: "secondary-secure"},
			{kind: "ingress", namespace: "fixture", name: "app-secondary-http", uid: "secondary-redirect"},
			{kind: "middleware", namespace: "fixture", name: "app-secondary-redirect", uid: "secondary-middleware"},
		},
	}
	for _, phase := range []gcPhase{gcPhaseBeforeDelete, gcPhaseAfterGC} {
		t.Run(string(phase), func(t *testing.T) {
			if err := gcValidatePreservedResources(want, want, phase); err != nil {
				t.Fatalf("unchanged shared resources and secondary route rejected: %v", err)
			}
			tests := []struct {
				name   string
				mutate func(*gcPreservationSnapshot)
			}{
				{name: "selected shared class missing", mutate: func(state *gcPreservationSnapshot) { state.selectedClass = "" }},
				{name: "unselected class missing", mutate: func(state *gcPreservationSnapshot) { state.otherClass = "" }},
				{name: "unrelated Secret missing", mutate: func(state *gcPreservationSnapshot) { state.secret = "" }},
				{name: "foreign route missing", mutate: func(state *gcPreservationSnapshot) { state.foreignRoute = "" }},
				{name: "foreign route claimed", mutate: func(state *gcPreservationSnapshot) { state.foreignUnowned = false }},
				{name: "secondary route missing", mutate: func(state *gcPreservationSnapshot) { state.secondary = state.secondary[1:] }},
			}
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					got := want
					got.secondary = append([]gcResourceIdentity(nil), want.secondary...)
					test.mutate(&got)
					if err := gcValidatePreservedResources(got, want, phase); err == nil {
						t.Fatal("preservation phase accepted a missing or changed shared/secondary resource")
					}
				})
			}
		})
	}
}

func gcFreePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("fixture local port allocation failed: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("fixture local port release failed: %v", err)
	}
	return fmt.Sprint(port)
}

func clientcmdLoadKubeconfig(raw []byte) (*clientcmdapi.Config, error) {
	return clientcmd.Load(raw)
}

func clientcmdRESTConfig(config *clientcmdapi.Config) (*rest.Config, error) {
	return clientcmd.NewNonInteractiveClientConfig(*config, config.CurrentContext, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
}
