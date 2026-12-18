//go:build traefikacceptance

// Run with: PAAS_HTTPS_DISPOSABLE=1 go test -tags=traefikacceptance -run '^TestVerifyRealTraefikRedirectTLSBackendAndChallengeFixture$' -count=1 ./internal/acceptance
package acceptance

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/operator"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const disposableOptIn = "PAAS_HTTPS_DISPOSABLE"
const imageSourceSetting = "PAAS_HTTPS_IMAGE_SOURCE"
const cacheImageSource = "cache"
const registryImageSource = "registry"
const fixtureCommandTimeout = 30 * time.Second
const dockerArchiveTimeout = 2 * time.Minute
const fixtureTotalBudget = 10 * time.Minute
const fixtureCleanupReserve = 4 * time.Minute
const fixtureDeadlineMargin = 15 * time.Second
const fixtureTempCleanupReserve = 30 * time.Second
const fixtureTempCleanupCommandTimeout = 30 * time.Second
const fixtureResourceCleanupDuration = fixtureCleanupReserve - fixtureTempCleanupReserve
const fixtureFailureDiagnosticLimit = 10 * time.Second
const fixtureDiagnosticCommandTimeout = 3 * time.Second
const fixtureApplicationCleanupLimit = 70 * time.Second
const fixtureManagerCleanupLimit = 15 * time.Second
const fixtureDockerCleanupCommandTimeout = 10 * time.Second
const pinnedK3sImage = "rancher/k3s@sha256:ca7f37d993d82ef0dcdcfecb2e0e2618ea541dbaffc620c8cedebe01a82acd0d"
const pinnedTraefikDigest = "f86a2cab1b5c649070c49f883c743dd32d8485a56e3368c5f93b9e91f1e91259"
const pinnedNginxImage = "docker.io/library/nginx@sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d"

type fixtureBudget struct {
	runCtx       context.Context
	cancelRun    context.CancelFunc
	runDeadline  time.Time
	cleanupLimit time.Time
}

func fixtureDeadlines(now, testDeadline time.Time) (runDeadline, cleanupLimit time.Time, ok bool) {
	maximumDeadline := now.Add(fixtureTotalBudget)
	if testDeadline.After(maximumDeadline) {
		testDeadline = maximumDeadline
	}
	cleanupLimit = testDeadline.Add(-fixtureDeadlineMargin)
	runDeadline = cleanupLimit.Add(-fixtureCleanupReserve)
	return runDeadline, cleanupLimit, runDeadline.After(now)
}

func boundedDeadline(now, parentDeadline time.Time, requested time.Duration) time.Time {
	deadline := now.Add(requested)
	if !parentDeadline.IsZero() && parentDeadline.Before(deadline) {
		return parentDeadline
	}
	return deadline
}

func withBoundedTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	parentDeadline, _ := parent.Deadline()
	deadline := boundedDeadline(time.Now(), parentDeadline, timeout)
	return context.WithDeadline(parent, deadline)
}

func newFixtureBudget(now, testDeadline time.Time) (*fixtureBudget, error) {
	runDeadline, cleanupLimit, ok := fixtureDeadlines(now, testDeadline)
	if !ok {
		return nil, fmt.Errorf("insufficient Go test deadline for bounded fixture execution and cleanup reserve")
	}
	runCtx, cancel := context.WithDeadline(context.Background(), runDeadline)
	return &fixtureBudget{runCtx: runCtx, cancelRun: cancel, runDeadline: runDeadline, cleanupLimit: cleanupLimit}, nil
}

func (b *fixtureBudget) cleanupContext() (context.Context, context.CancelFunc) {
	return b.cleanupContextAt(time.Now())
}

func (b *fixtureBudget) cleanupContextAt(now time.Time) (context.Context, context.CancelFunc) {
	deadline := fixtureResourceCleanupDeadline(now, b.cleanupLimit)
	return context.WithDeadline(context.Background(), deadline)
}

func fixtureResourceCleanupDeadline(now, cleanupLimit time.Time) time.Time {
	deadline := now.Add(fixtureResourceCleanupDuration)
	reserveCap := cleanupLimit.Add(-fixtureTempCleanupReserve)
	if reserveCap.Before(deadline) {
		deadline = reserveCap
	}
	return deadline
}

func (b *fixtureBudget) tempCleanupContext() (context.Context, context.CancelFunc) {
	deadline := boundedDeadline(time.Now(), b.cleanupLimit, fixtureTempCleanupCommandTimeout)
	return context.WithDeadline(context.Background(), deadline)
}

func (b *fixtureBudget) failureDiagnosticContext() (context.Context, context.CancelFunc) {
	deadline := boundedDeadline(time.Now(), b.cleanupLimit.Add(-fixtureTempCleanupReserve), fixtureFailureDiagnosticLimit)
	return context.WithDeadline(context.Background(), deadline)
}

func (b *fixtureBudget) managerContext() (context.Context, context.CancelFunc) {
	return context.WithDeadline(context.Background(), b.cleanupLimit)
}

func registerFixtureCleanupCallbacks(register func(func()), resourceCleanup, tempCleanup func()) {
	register(tempCleanup)
	register(resourceCleanup)
}

func fixtureCleanupTarget(runAttempted bool, containerID, exactName string, exactNameFound bool) (string, bool) {
	if !runAttempted {
		return "", false
	}
	if containerID != "" {
		return containerID, true
	}
	if exactNameFound {
		return exactName, true
	}
	return "", false
}

type fixtureCleanup struct {
	budget           *fixtureBudget
	docker           string
	containerName    string
	containerID      string
	containerAttempt bool
	imageTag         string
	volumes          []string
	volumesCaptured  bool
	kube             client.Client
	app              *paasv1alpha1.Application
	appUID           types.UID
	stopManager      context.CancelFunc
	managerDone      <-chan error
	tempRoot         string
}

type fixtureMount struct {
	Type string `json:"Type"`
	Name string `json:"Name"`
}

func fixtureVolumeNames(mounts []fixtureMount) ([]string, bool) {
	seen := make(map[string]struct{})
	var names []string
	for _, mount := range mounts {
		if mount.Type != "volume" {
			continue
		}
		if mount.Name == "" {
			return nil, false
		}
		if _, ok := seen[mount.Name]; !ok {
			names = append(names, mount.Name)
			seen[mount.Name] = struct{}{}
		}
	}
	return names, true
}

func TestVerifyRealTraefikRedirectTLSBackendAndChallengeFixture(t *testing.T) {
	ctrl.SetLogger(logr.Discard())
	if os.Getenv(disposableOptIn) != "1" {
		t.Fatalf("set %s=1 to authorize creation and deletion of a new disposable local Docker/k3s fixture; no existing cluster is used", disposableOptIn)
	}
	testDeadline, ok := t.Deadline()
	if !ok {
		t.Fatal("Go test timeout is required to reserve bounded fixture cleanup time")
	}
	budget, err := newFixtureBudget(time.Now(), testDeadline)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(budget.cancelRun)
	imageSource, err := parseFixtureImageSource(os.Getenv(imageSourceSetting))
	if err != nil {
		t.Fatal(err)
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal("Docker CLI is required")
	}
	kubectl, err := exec.LookPath("kubectl")
	if err != nil {
		t.Fatal("kubectl is required for the isolated fixture only")
	}
	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		t.Fatal("could not create isolated fixture identity")
	}
	name := fmt.Sprintf("paas-https-fixture-%x", idBytes)
	tempRoot, err := os.MkdirTemp("", "paas-https-fixture-*")
	if err != nil {
		t.Fatal("could not allocate isolated fixture temporary directory")
	}
	cleanup := &fixtureCleanup{budget: budget, docker: docker, containerName: name, tempRoot: tempRoot}
	registerFixtureCleanupCallbacks(t.Cleanup, func() { cleanup.run(t) }, func() { cleanup.removeTempRoot(t) })
	t.Cleanup(func() { cleanup.captureFailureDiagnostics(t) })
	k3sImage, fixtureImage := "rancher/k3s:v1.37.1-k3s1", ""
	if imageSource == registryImageSource {
		k3sImage = pinnedK3sImage
		runQuiet(t, budget.runCtx, "verify cached outer k3s digest", docker, "image", "inspect", k3sImage)
		fixtureImage = pinnedNginxImage
		t.Log("registry image mode selected fixed public digest references; no host image export or host-only app tag")
	} else {
		for _, image := range []string{k3sImage, "rancher/mirrored-library-traefik:3.7.13", "nginx:latest"} {
			runQuiet(t, budget.runCtx, "inspect cached image", docker, "image", "inspect", image)
		}
		nginxID := strings.TrimSpace(string(runOutput(t, budget.runCtx, "read cached nginx image ID", docker, "image", "inspect", "--format", "{{.Id}}", "nginx:latest")))
		fixtureImage = fmt.Sprintf("paas-https-fixture/nginx:%x", idBytes)
		cleanup.imageTag = fixtureImage
		runQuiet(t, budget.runCtx, "create unique cached nginx tag", docker, "tag", "nginx:latest", fixtureImage)
		if got := strings.TrimSpace(string(runOutput(t, budget.runCtx, "verify unique nginx tag", docker, "image", "inspect", "--format", "{{.Id}}", fixtureImage))); got != nginxID {
			t.Fatal("synthetic nginx tag did not preserve the cached image ID")
		}
		t.Logf("using existing nginx content ID %s through unique fixture tag (no pull)", nginxID)
	}
	temp := tempRoot
	archive := ""
	if imageSource == cacheImageSource {
		archive = filepath.Join(temp, "images.tar")
		runQuietTimeout(t, budget.runCtx, "export cached cluster dependencies and nginx", dockerArchiveTimeout, docker, append([]string{"save", "-o", archive},
			"rancher/mirrored-library-traefik:3.7.13",
			"rancher/mirrored-coredns-coredns:1.14.7",
			"rancher/local-path-provisioner:v0.0.37",
			"rancher/klipper-helm:v0.13.3-build20260727",
			"rancher/mirrored-metrics-server:v0.9.0",
			"rancher/klipper-lb:v0.4.17",
			"rancher/mirrored-pause:3.10.2",
			fixtureImage)...)
	}

	manifest := filepath.Join(temp, "https-fixture.yaml")
	if err := os.WriteFile(manifest, []byte(traefikChartConfigForImageSource(imageSource)), 0o600); err != nil {
		t.Fatal("could not write synthetic Traefik chart fixture")
	}
	args := []string{"run", "-d", "--pull=never", "--privileged", "--name", name,
		"-p", "127.0.0.1::6443/tcp", "-p", "127.0.0.1::9080/tcp", "-p", "127.0.0.1::9443/tcp",
		"-v", manifest + ":/var/lib/rancher/k3s/server/manifests/https-fixture.yaml:ro",
		k3sImage, "server"}
	if imageSource == cacheImageSource {
		mountAndImage := append([]string{"-v", archive + ":/var/lib/rancher/k3s/agent/images/https-fixture.tar"}, args[len(args)-2:]...)
		args = append(args[:len(args)-2], mountAndImage...)
	}
	if lines, err := dockerLines(budget.runCtx, fixtureCommandTimeout, docker, "container", "ls", "-aq", "--filter", "name=^/"+name+"$"); err != nil || len(lines) != 0 {
		t.Fatal("unique fixture container name is unavailable; no existing container was modified")
	}
	cleanup.containerAttempt = true
	runQuiet(t, budget.runCtx, "start unique disposable k3s container", docker, args...)
	cleanup.containerID = strings.TrimSpace(string(runOutput(t, budget.runCtx, "inspect unique disposable container", docker, "inspect", "--format", "{{.Id}}", name)))
	rawMounts := runOutput(t, budget.runCtx, "inspect unique container mounts", docker, "inspect", "--format", "{{json .Mounts}}", cleanup.containerID)
	var mounts []fixtureMount
	if err := json.Unmarshal(rawMounts, &mounts); err != nil {
		t.Fatal("fixture container mounts could not be safely enumerated")
	}
	var volumesOK bool
	cleanup.volumes, volumesOK = fixtureVolumeNames(mounts)
	if !volumesOK {
		t.Fatal("fixture anonymous volume name was missing from the exact container mount inventory")
	}
	cleanup.volumesCaptured = true

	hostPort := func(port string) string {
		out := runOutput(t, budget.runCtx, "inspect unique container port mapping", docker, "port", name, port)
		_, value, err := net.SplitHostPort(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatalf("isolated Docker port mapping unavailable for %s", port)
		}
		return value
	}
	apiPort, httpPort, httpsPort := hostPort("6443/tcp"), hostPort("9080/tcp"), hostPort("9443/tcp")
	waitFor(t, budget.runCtx, 3*time.Minute, "isolated k3s API", func(ctx context.Context) bool {
		_, err := executeFixtureCommand(ctx, "check isolated API credential-file readiness", 5*time.Second, docker, "exec", name, "test", "-s", "/etc/rancher/k3s/k3s.yaml")
		return err == nil
	})
	rawConfig := runOutput(t, budget.runCtx, "read isolated cluster client config in memory", docker, "exec", name, "cat", "/etc/rancher/k3s/k3s.yaml")
	restConfig, err := clientcmd.RESTConfigFromKubeConfig(rawConfig)
	if err != nil {
		t.Fatal("isolated cluster client configuration could not be loaded")
	}
	restConfig.Host = "https://127.0.0.1:" + apiPort
	restConfig.Timeout = 10 * time.Second
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, batchv1.AddToScheme, networkingv1.AddToScheme, discoveryv1.AddToScheme, apiextensionsv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal("isolated client scheme setup failed")
		}
	}
	kube, err := client.New(restConfig, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("isolated Kubernetes client setup failed")
	}
	cleanup.kube = kube
	ctx := budget.runCtx
	waitFor(t, ctx, 3*time.Minute, "isolated Kubernetes API readiness", func(ctx context.Context) bool {
		var nodes corev1.NodeList
		return kube.List(ctx, &nodes) == nil && len(nodes.Items) > 0
	})
	kubeAPI, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		t.Fatal("isolated Kubernetes discovery client setup failed")
	}
	serverVersion := &version.Info{}
	versionJSON, err := kubeAPI.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Raw()
	if err != nil || json.Unmarshal(versionJSON, serverVersion) != nil {
		t.Fatal("isolated Kubernetes server version could not be read")
	}
	t.Logf("observed disposable Kubernetes gitVersion=%s", serverVersion.GitVersion)
	nodes := &corev1.NodeList{}
	if err := kube.List(ctx, nodes); err != nil {
		t.Fatal("isolated node platform could not be inspected")
	}
	for _, node := range nodes.Items {
		t.Logf("observed isolated node operatingSystem=%s architecture=%s kubeletVersion=%s",
			node.Status.NodeInfo.OperatingSystem, node.Status.NodeInfo.Architecture, node.Status.NodeInfo.KubeletVersion)
	}
	kubeconfigFile := writeFixtureKubeconfig(t, temp, rawConfig, apiPort)
	if err := applyFixtureCRDs(ctx, t, kubectl, kubeconfigFile); err != nil {
		t.Fatal("test-only API fixtures could not be installed")
	}
	waitFor(t, ctx, 90*time.Second, "Application CRD Established and served", func(ctx context.Context) bool {
		if _, err := executeFixtureCommand(ctx, "wait for Application CRD", 5*time.Second, kubectl, "--kubeconfig", kubeconfigFile, "wait", "--for=condition=Established", "crd/applications.paas.mhmirzaei.ir", "--timeout=2s"); err != nil {
			return false
		}
		_, err := executeFixtureCommand(ctx, "check Application API discovery", 5*time.Second, kubectl, "--kubeconfig", kubeconfigFile, "get", "--raw=/apis/paas.mhmirzaei.ir/v1alpha1")
		return err == nil
	})
	waitFor(t, ctx, 3*time.Minute, "Traefik's built-in Middleware and TLSStore CRDs", func(ctx context.Context) bool {
		for _, crd := range []string{"middlewares.traefik.io", "tlsstores.traefik.io"} {
			if _, err := executeFixtureCommand(ctx, "check built-in Traefik CRD", 5*time.Second, kubectl, "--kubeconfig", kubeconfigFile, "get", "crd", crd); err != nil {
				return false
			}
		}
		return true
	})
	traefikImage, traefikImageID := waitTraefikImage(t, ctx, kube)
	t.Logf("observed running Traefik image=%s imageID=%s", traefikImage, traefikImageID)
	if imageSource == registryImageSource && (!strings.Contains(traefikImage, "rancher/mirrored-library-traefik") ||
		!strings.Contains(traefikImage, pinnedTraefikDigest)) {
		t.Fatalf("running Traefik image did not use the authorized digest reference")
	}
	caPEM, appCert, appKey := writeSyntheticCertificates(t, temp)
	if err := installSyntheticTraefikTLS(ctx, t, kube, kubectl, kubeconfigFile, tempRoot, appCert, appKey); err != nil {
		t.Fatal("synthetic Traefik TLS fixture could not be installed")
	}
	if err := createFixtureNamespaceAndClass(ctx, t, kube); err != nil {
		t.Fatal("isolated namespace and IngressClass setup failed")
	}

	certDir := filepath.Join(temp, "webhook")
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		t.Fatal("webhook certificate fixture directory could not be created")
	}
	writeCertificate(t, certDir, "tls.crt", "tls.key", "operator.test")
	healthPort := freePort(t)
	webhookPort := freePort(t)
	parsed, err := operator.ParseConfig([]string{
		"--namespaces=https-fixture", "--ingress-class=edge-fixture", "--network-mode=traefik-https",
		"--traefik-http-entrypoint=clear", "--traefik-https-entrypoint=secure", "--traefik-certificate-resolver=fixture",
		"--cert-dir=" + certDir, "--webhook-port=" + webhookPort, "--health-address=127.0.0.1:" + healthPort,
	})
	if err != nil {
		t.Fatal("production Operator configuration rejected the synthetic fixture settings")
	}
	manager, err := operator.NewManager(restConfig, parsed)
	if err != nil {
		t.Fatal("production Operator Manager could not be initialized")
	}
	managerCtx, stopManager := budget.managerContext()
	managerDone := make(chan error, 1)
	go func() { managerDone <- manager.Start(managerCtx) }()
	cleanup.stopManager, cleanup.managerDone = stopManager, managerDone
	waitFor(t, ctx, 45*time.Second, "production Manager cache and webhook readiness", func(context.Context) bool {
		return manager.GetWebhookServer().StartedChecker()(nil) == nil
	})

	app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "https-fixture", Name: "https-app"}, Spec: paasv1alpha1.ApplicationSpec{
		Image: fixtureImage, Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		Port: int32Pointer(80), Domain: stringPointer("app.example.test"),
	}}
	if imageSource == registryImageSource && app.Spec.Image != pinnedNginxImage {
		t.Fatal("registry mode did not select the approved pinned nginx digest")
	}
	if err := kube.Create(ctx, app); err != nil {
		t.Fatal("synthetic Application could not be created")
	}
	appUID := app.UID
	cleanup.kube, cleanup.app, cleanup.appUID = kube, app, appUID
	waitFor(t, ctx, 3*time.Minute, "production Application, backend, Ingresses, and Middleware", func(ctx context.Context) bool {
		return fixtureReady(ctx, kube, app, "fixture", "clear", "secure")
	})
	assertTraefikEffectiveResources(t, ctx, kube, app)
	waitFor(t, ctx, 2*time.Minute, "nginx backend Pod readiness", func(ctx context.Context) bool { return backendReady(ctx, kube, app) })
	for _, listener := range []string{"127.0.0.1:" + httpPort, "127.0.0.1:" + httpsPort} {
		target := listener
		waitFor(t, ctx, 90*time.Second, "isolated Traefik listener "+strings.TrimPrefix(target, "127.0.0.1:"), func(ctx context.Context) bool {
			conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", target)
			if err != nil {
				return false
			}
			_ = conn.Close()
			return true
		})
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("synthetic fixture CA could not be trusted")
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", "127.0.0.1:"+httpPort)
	}
	httpClient := &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: dial}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redirectURL := "http://app.example.test/hello%20world/nested?x=a%2Fb&n=1"
	wantLocation := "https://app.example.test/hello%20world/nested?x=a%2Fb&n=1"
	response := waitHTTP(ctx, t, httpClient, redirectURL, func(response *http.Response, _ []byte) bool {
		return response.StatusCode == http.StatusMovedPermanently &&
			response.Header.Get("Location") == wantLocation
	})
	body := readAndClose(t, response)
	if response.StatusCode != http.StatusMovedPermanently || response.Header.Get("Location") != wantLocation {
		t.Fatalf("HTTP redirect status/location mismatch: status=%d location=%q", response.StatusCode, response.Header.Get("Location"))
	}
	if strings.Contains(string(body), "Welcome to nginx!") {
		t.Error("HTTP request reached the nginx backend instead of redirecting")
	}

	httpsDial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", "127.0.0.1:"+httpsPort)
	}
	assertFixtureTLS(ctx, t, httpsDial, pool)
	httpsClient := &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: httpsDial, TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "app.example.test"}}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	secureResponse := waitHTTP(ctx, t, httpsClient, "https://app.example.test/", func(response *http.Response, body []byte) bool {
		return response.StatusCode == http.StatusOK && strings.Contains(string(body), "Welcome to nginx!") && response.Header.Get("Location") == ""
	})
	secureBody := readAndClose(t, secureResponse)
	if secureResponse.StatusCode != http.StatusOK || !strings.Contains(string(secureBody), "Welcome to nginx!") || secureResponse.Header.Get("Location") != "" {
		t.Fatalf("HTTPS backend response mismatch: status=%d", secureResponse.StatusCode)
	}
	challenge := waitHTTP(ctx, t, httpClient, "http://app.example.test/.well-known/acme-challenge/nonexistent-fixture-token", func(response *http.Response, _ []byte) bool {
		return response.StatusCode == http.StatusNotFound && response.Header.Get("Location") == ""
	})
	if challenge.StatusCode != http.StatusNotFound || challenge.Header.Get("Location") != "" {
		t.Fatalf("unknown offline HTTP-01 token did not reach internal challenge handling: status=%d location=%q", challenge.StatusCode, challenge.Header.Get("Location"))
	}
	t.Log("isolated production Manager/Traefik redirect, trusted synthetic TLS, nginx backend, and unknown offline HTTP-01 routing passed; no public or successful ACME issuance or renewal is claimed; the resolver fixture points only to an unreachable loopback CA")

}

func assertFixtureTLS(ctx context.Context, t *testing.T, dial func(context.Context, string, string) (net.Conn, error), roots *x509.CertPool) {
	t.Helper()
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := dial(dialCtx, "tcp", "app.example.test:443")
	if err != nil {
		t.Fatal("synthetic HTTPS endpoint could not be reached")
	}
	defer raw.Close()
	conn := tls.Client(raw, &tls.Config{RootCAs: roots, ServerName: "app.example.test", MinVersion: tls.VersionTLS12})
	deadline, ok := dialCtx.Deadline()
	if !ok || conn.SetDeadline(deadline) != nil {
		t.Fatal("synthetic TLS handshake deadline could not be set")
	}
	if err := conn.HandshakeContext(dialCtx); err != nil {
		t.Fatal("synthetic TLS chain or hostname verification failed")
	}
	state := conn.ConnectionState()
	_ = conn.SetDeadline(time.Time{})
	if len(state.PeerCertificates) == 0 {
		t.Fatal("Traefik returned no fixture certificate")
	}
	if err := state.PeerCertificates[0].VerifyHostname("app.example.test"); err != nil {
		t.Fatal("synthetic certificate hostname does not match the Application domain")
	}
	if _, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: roots, DNSName: "app.example.test"}); err != nil {
		t.Fatal("synthetic certificate chain does not terminate at the trusted fixture CA")
	}
}

const traefikChartConfig = `apiVersion: helm.cattle.io/v1
kind: HelmChartConfig
metadata:
  name: traefik
  namespace: kube-system
spec:
  valuesContent: |-
    hostNetwork: true
    ports:
      web:
        port: 8000
        expose:
          default: true
      websecure:
        port: 8443
        expose:
          default: true
    providers:
      kubernetesIngress:
        ingressClass: edge-fixture
      kubernetesCRD:
        ingressClass: edge-fixture
    additionalArguments:
      - "--entrypoints.clear.address=:9080"
      - "--entrypoints.secure.address=:9443"
      - "--certificatesresolvers.fixture.acme.caserver=https://127.0.0.1:1/directory"
      - "--certificatesresolvers.fixture.acme.storage=/data/fixture-acme.json"
      - "--certificatesresolvers.fixture.acme.httpchallenge.entrypoint=clear"
    # image-source override
`

func traefikChartConfigForImageSource(source string) string {
	if source != registryImageSource {
		return traefikChartConfig
	}
	imageValues := `    image:
      repository: rancher/mirrored-library-traefik
      tag: 3.7.13
      digest: sha256:` + pinnedTraefikDigest + `
      pullPolicy: IfNotPresent
    versionOverride: 3.7.13
`
	return strings.Replace(traefikChartConfig, "    # image-source override", imageValues, 1)
}

func parseFixtureImageSource(raw string) (string, error) {
	if raw == "" {
		return cacheImageSource, nil
	}
	if raw == cacheImageSource || raw == registryImageSource {
		return raw, nil
	}
	return "", fmt.Errorf("%s must be empty, %q, or %q", imageSourceSetting, cacheImageSource, registryImageSource)
}

func TestHTTPSFixtureImageSourceSelection(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
		bad   bool
	}{
		{"", cacheImageSource, false},
		{cacheImageSource, cacheImageSource, false},
		{registryImageSource, registryImageSource, false},
		{"Registry", "", true},
		{" remote ", "", true},
	} {
		got, err := parseFixtureImageSource(test.input)
		if test.bad {
			if err == nil {
				t.Errorf("parseFixtureImageSource(%q) unexpectedly succeeded", test.input)
			}
			continue
		}
		if err != nil || got != test.want {
			t.Errorf("parseFixtureImageSource(%q) = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
}

func TestTraefikFixtureImageSourceDoesNotChangeDefaultArchiveMode(t *testing.T) {
	cacheConfig := traefikChartConfigForImageSource(cacheImageSource)
	registryConfig := traefikChartConfigForImageSource(registryImageSource)
	if strings.Contains(cacheConfig, pinnedTraefikDigest) {
		t.Error("default cache mode unexpectedly overrides the existing Traefik image")
	}
	if !strings.Contains(registryConfig, "rancher/mirrored-library-traefik") ||
		!strings.Contains(registryConfig, "digest: sha256:"+pinnedTraefikDigest) ||
		!strings.Contains(registryConfig, "repository: rancher/mirrored-library-traefik") ||
		!strings.Contains(registryConfig, "tag: 3.7.13") ||
		!strings.Contains(registryConfig, "versionOverride: 3.7.13") ||
		!strings.Contains(registryConfig, "pullPolicy: IfNotPresent") {
		t.Error("registry mode does not pin Traefik to the approved public digest")
	}
	if strings.Contains(registryConfig, "      name: rancher/mirrored-library-traefik") {
		t.Error("registry mode uses the unsupported image.name chart value")
	}
	wantImageValues := "    image:\n" +
		"      repository: rancher/mirrored-library-traefik\n" +
		"      tag: 3.7.13\n" +
		"      digest: sha256:" + pinnedTraefikDigest + "\n" +
		"      pullPolicy: IfNotPresent\n" +
		"    versionOverride: 3.7.13\n"
	if !strings.Contains(registryConfig, wantImageValues) {
		t.Error("registry mode image values do not exactly match the verified chart contract")
	}
}

func TestFixtureDeadlineReserveAndClamping(t *testing.T) {
	now := time.Unix(1000, 0)
	testDeadline := now.Add(10 * time.Minute)
	runDeadline, cleanupDeadline, ok := fixtureDeadlines(now, testDeadline)
	if !ok {
		t.Fatal("expected 10-minute test budget to fit bounded setup and cleanup")
	}
	if want := testDeadline.Add(-fixtureCleanupReserve - fixtureDeadlineMargin); !runDeadline.Equal(want) {
		t.Errorf("run deadline = %s, want %s", runDeadline, want)
	}
	if want := testDeadline.Add(-fixtureDeadlineMargin); !cleanupDeadline.Equal(want) {
		t.Errorf("cleanup limit = %s, want %s", cleanupDeadline, want)
	}
	cappedRun, cappedCleanup, ok := fixtureDeadlines(now, now.Add(30*time.Minute))
	if !ok || !cappedRun.Equal(runDeadline) || !cappedCleanup.Equal(cleanupDeadline) {
		t.Error("fixture budget did not cap a larger Go test timeout to ten minutes")
	}
	if got, want := boundedDeadline(now, runDeadline, 9*time.Minute), runDeadline; !got.Equal(want) {
		t.Errorf("global deadline clamp = %s, want %s", got, want)
	}
	if got, want := boundedDeadline(now, runDeadline, time.Minute), now.Add(time.Minute); !got.Equal(want) {
		t.Errorf("local-stage deadline = %s, want %s", got, want)
	}
	if _, err := newFixtureBudget(now, now.Add(fixtureCleanupReserve+fixtureDeadlineMargin)); err == nil {
		t.Error("budget without positive setup time unexpectedly succeeded")
	}
}

func TestFixtureFailureDiagnosticContextIsBoundedByCleanupAndTempReserve(t *testing.T) {
	now := time.Now()
	budget := &fixtureBudget{cleanupLimit: now.Add(time.Minute)}
	ctx, cancel := budget.failureDiagnosticContext()
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("failure diagnostic context has no deadline")
	}
	if remaining := time.Until(deadline); remaining <= 0 || remaining > fixtureFailureDiagnosticLimit {
		t.Fatalf("failure diagnostic context remaining time = %s, want (0, %s]", remaining, fixtureFailureDiagnosticLimit)
	}
	if cap := budget.cleanupLimit.Add(-fixtureTempCleanupReserve); deadline.After(cap) {
		t.Fatalf("failure diagnostics deadline %s exceeds resource cleanup cap %s", deadline, cap)
	}
}

func TestFixtureDiagnosticSanitizerPreservesFatalStageAndReason(t *testing.T) {
	input := "https_traefik_test.go:351: fixture execution ended while waiting for Traefik CRDs: forbidden token=sensitive /Users/example/private.txt\n"
	got := sanitizeFixtureDiagnosticText(input)
	for _, want := range []string{"https_traefik_test.go:351:", "waiting for Traefik CRDs", "forbidden", "token=<REDACTED>", "<PRIVATE_PATH>"} {
		if !strings.Contains(got, want) {
			t.Errorf("sanitized fatal line %q does not retain %q", got, want)
		}
	}
	if strings.Contains(got, "sensitive") || strings.Contains(got, "/Users/example") {
		t.Errorf("sanitized fatal line retained a sensitive value: %q", got)
	}
}

func TestFixtureDiagnosticErrorRetainsAPIStatusReasonAndCodeOnly(t *testing.T) {
	err := apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "fixture", fmt.Errorf("credential=sensitive"))
	got := fixtureDiagnosticError(err)
	if got != "reason=Forbidden code=403" {
		t.Fatalf("fixtureDiagnosticError() = %q, want API reason/code without message", got)
	}
}

func TestFixtureDiagnosticImageOnlyEmitsApprovedReferences(t *testing.T) {
	approved := "docker.io/rancher/mirrored-library-busybox:1.37.0"
	if got := fixtureDiagnosticImage(approved); got != strings.TrimPrefix(approved, "docker.io/") {
		t.Fatalf("fixtureDiagnosticImage(approved) = %q", got)
	}
	if got := fixtureDiagnosticImage("registry.example.invalid/unapproved/image:latest"); got != "<unapproved-image-reference>" {
		t.Fatalf("fixtureDiagnosticImage(unapproved) = %q", got)
	}
}

func TestFixtureCleanupCallbacksRunBeforeTemporaryDirectoryRemoval(t *testing.T) {
	var callbacks []func()
	var order []string
	registerFixtureCleanupCallbacks(func(callback func()) {
		callbacks = append(callbacks, callback)
	}, func() {
		order = append(order, "resources")
	}, func() {
		order = append(order, "temporary-directory")
	})
	for i := len(callbacks) - 1; i >= 0; i-- {
		callbacks[i]()
	}
	if len(order) != 2 || order[0] != "resources" || order[1] != "temporary-directory" {
		t.Fatalf("cleanup callback order = %v, want [resources temporary-directory]", order)
	}
}

func TestFixtureCleanupContextProtectsTemporaryDirectoryReserve(t *testing.T) {
	testStart := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	runDeadline, cleanupLimit, ok := fixtureDeadlines(testStart, testStart.Add(20*time.Minute))
	if !ok {
		t.Fatal("expected valid fixture deadlines")
	}
	if got := testStart.Add(fixtureTotalBudget).Sub(cleanupLimit); got != fixtureDeadlineMargin {
		t.Fatalf("final deadline margin = %s, want %s", got, fixtureDeadlineMargin)
	}
	if fixtureTempCleanupCommandTimeout > fixtureTempCleanupReserve {
		t.Fatalf("temporary directory command timeout %s exceeds its reserved interval %s", fixtureTempCleanupCommandTimeout, fixtureTempCleanupReserve)
	}
	resourceCap := cleanupLimit.Add(-fixtureTempCleanupReserve)
	for _, test := range []struct {
		name       string
		offset     time.Duration
		want       time.Time
		wantActive bool
	}{
		{name: "early", offset: -time.Minute, want: runDeadline.Add(2*time.Minute + 30*time.Second), wantActive: true},
		{name: "on time", offset: 0, want: resourceCap, wantActive: true},
		{name: "one second late", offset: time.Second, want: resourceCap, wantActive: true},
		{name: "very late", offset: 4 * time.Minute, want: resourceCap, wantActive: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := runDeadline.Add(test.offset)
			budget := &fixtureBudget{cleanupLimit: cleanupLimit}
			ctx, cancel := budget.cleanupContextAt(entry)
			defer cancel()
			deadline, ok := ctx.Deadline()
			if !ok || !deadline.Equal(test.want) {
				t.Fatalf("cleanupContextAt() deadline = %s, %t; want %s", deadline, ok, test.want)
			}
			if active := deadline.After(entry); active != test.wantActive {
				t.Fatalf("cleanupContextAt() active at entry = %t, want %t (deadline %s, entry %s)", active, test.wantActive, deadline, entry)
			}
		})
	}
}

func TestFixtureCleanupTargetIsExactAndSkipsAbsentContainer(t *testing.T) {
	for _, test := range []struct {
		name         string
		runAttempted bool
		id           string
		exactFound   bool
		wantTarget   string
		wantCleanup  bool
	}{
		{name: "no attempted creation", runAttempted: false, exactFound: true},
		{name: "failed run created nothing", runAttempted: true, exactFound: false},
		{name: "created container found by exact name", runAttempted: true, exactFound: true, wantTarget: "fixture-unique", wantCleanup: true},
		{name: "known created ID is authoritative", runAttempted: true, id: "owned-id", wantTarget: "owned-id", wantCleanup: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, cleanup := fixtureCleanupTarget(test.runAttempted, test.id, "fixture-unique", test.exactFound)
			if target != test.wantTarget || cleanup != test.wantCleanup {
				t.Fatalf("fixtureCleanupTarget() = (%q, %t), want (%q, %t)", target, cleanup, test.wantTarget, test.wantCleanup)
			}
		})
	}
}

func TestFixtureVolumeInventoryRejectsUnnamedVolumes(t *testing.T) {
	names, ok := fixtureVolumeNames([]fixtureMount{
		{Type: "bind"},
		{Type: "volume", Name: "owned-one"},
		{Type: "volume", Name: "owned-one"},
		{Type: "volume", Name: "owned-two"},
	})
	if !ok || len(names) != 2 || names[0] != "owned-one" || names[1] != "owned-two" {
		t.Fatalf("fixtureVolumeNames() = (%v, %t), want ([owned-one owned-two], true)", names, ok)
	}
	if names, ok := fixtureVolumeNames([]fixtureMount{{Type: "volume"}}); ok || names != nil {
		t.Fatalf("unnamed volume inventory = (%v, %t), want (nil, false)", names, ok)
	}
}

func runQuiet(t *testing.T, ctx context.Context, stage, command string, args ...string) {
	t.Helper()
	runQuietTimeout(t, ctx, stage, fixtureCommandTimeout, command, args...)
}

func runQuietTimeout(t *testing.T, ctx context.Context, stage string, timeout time.Duration, command string, args ...string) {
	t.Helper()
	if _, err := executeFixtureCommand(ctx, stage, timeout, command, args...); err != nil {
		t.Fatal(err)
	}
}

func runOutput(t *testing.T, ctx context.Context, stage, command string, args ...string) []byte {
	t.Helper()
	out, err := executeFixtureCommand(ctx, stage, fixtureCommandTimeout, command, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func executeFixtureCommand(parent context.Context, stage string, timeout time.Duration, command string, args ...string) ([]byte, error) {
	ctx, cancel := withBoundedTimeout(parent, timeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, command, args...).Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("fixture command stage %q ended at its bounded context (%v); child process was canceled", stage, ctx.Err())
	}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("fixture command stage %q exited with code %d before the %s deadline", stage, exitErr.ExitCode(), timeout)
		}
		return nil, fmt.Errorf("fixture command stage %q failed", stage)
	}
	return output, nil
}

func dockerLines(ctx context.Context, timeout time.Duration, docker string, args ...string) ([]string, error) {
	output, err := executeFixtureCommand(ctx, "scoped Docker cleanup verification", timeout, docker, args...)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(output))
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\n"), nil
}

func (cleanup *fixtureCleanup) run(t *testing.T) {
	t.Helper()
	ctx, cancel := cleanup.budget.cleanupContext()
	defer cancel()
	if cleanup.app != nil && cleanup.kube != nil {
		deleteFixtureApplication(t, ctx, cleanup.kube, cleanup.app, cleanup.appUID)
	}
	if cleanup.stopManager != nil {
		cleanup.stopManager()
		managerTimer := time.NewTimer(fixtureManagerCleanupLimit)
		select {
		case <-cleanup.managerDone:
			managerTimer.Stop()
		case <-managerTimer.C:
			t.Error("production Manager did not stop within its bounded cleanup period")
		case <-ctx.Done():
			managerTimer.Stop()
			t.Errorf("production Manager did not stop within the reserved cleanup budget: %v", ctx.Err())
		}
	}
	if cleanup.containerAttempt {
		cleanupDisposableDocker(t, ctx, cleanup)
	}
	if cleanup.imageTag != "" {
		cleanupFixtureImageTag(t, ctx, cleanup.docker, cleanup.imageTag)
	}
}

var (
	fixtureDiagnosticPrivatePath = regexp.MustCompile(`(?:/private/var/folders|/Users)/[^\s,:]+`)
	fixtureDiagnosticCredential  = regexp.MustCompile(`(?i)\b(token|password|authorization|credential|secret)([=:]\s*)[^\s,;]+`)
	fixtureDiagnosticURLUserinfo = regexp.MustCompile(`(?i)(https?://)[^/@\s:]+:[^/@\s]+@`)
	fixtureDiagnosticIPv4        = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`)
)

func sanitizeFixtureDiagnosticText(text string) string {
	text = fixtureDiagnosticPrivatePath.ReplaceAllString(text, "<PRIVATE_PATH>")
	text = fixtureDiagnosticURLUserinfo.ReplaceAllString(text, "${1}<URL_CREDENTIALS_REDACTED>@")
	text = fixtureDiagnosticCredential.ReplaceAllString(text, "${1}${2}<REDACTED>")
	return fixtureDiagnosticIPv4.ReplaceAllString(text, "<ADDRESS>")
}

func fixtureDiagnosticError(err error) string {
	if err == nil {
		return "reason=None code=0"
	}
	var statusErr *apierrors.StatusError
	if errors.As(err, &statusErr) {
		return fmt.Sprintf("reason=%s code=%d", safeFixtureDiagnosticToken(string(statusErr.ErrStatus.Reason)), statusErr.ErrStatus.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "reason=DeadlineExceeded code=0"
	}
	if errors.Is(err, context.Canceled) {
		return "reason=Canceled code=0"
	}
	return fmt.Sprintf("reason=Other code=0 errorType=%T", err)
}

func safeFixtureDiagnosticToken(value string) string {
	if value == "" {
		return "None"
	}
	var b strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func (cleanup *fixtureCleanup) captureFailureDiagnostics(t *testing.T) {
	t.Helper()
	if !t.Failed() {
		return
	}
	ctx, cancel := cleanup.budget.failureDiagnosticContext()
	defer cancel()
	t.Log("fixture failure diagnostics: bounded structured status only; Secret data, kubeconfig, events, and raw logs are not inspected")
	if cleanup.containerAttempt {
		output, err := executeFixtureCommand(ctx, "inspect exact fixture container state for failure diagnostics", fixtureDiagnosticCommandTimeout,
			cleanup.docker, "inspect", "--format", "{{.State.Status}}", cleanup.containerName)
		if err != nil {
			t.Logf("fixture diagnostic container state unavailable: %s", sanitizeFixtureDiagnosticText(err.Error()))
		} else {
			t.Logf("fixture diagnostic exact container state=%s", safeFixtureDiagnosticToken(strings.TrimSpace(string(output))))
		}
	}
	if cleanup.kube == nil {
		t.Log("fixture diagnostic Kubernetes client unavailable; no cluster objects queried")
		return
	}
	if err := ctx.Err(); err != nil {
		t.Logf("fixture diagnostic collection ended at its bounded deadline: %s", fixtureDiagnosticError(err))
		return
	}
	nodes := &corev1.NodeList{}
	if err := cleanup.kube.List(ctx, nodes); err != nil {
		t.Logf("fixture diagnostic node query failed: %s", fixtureDiagnosticError(err))
	} else {
		t.Logf("fixture diagnostic API nodes query=ok count=%d", len(nodes.Items))
	}
	for _, name := range []string{"traefik", "traefik-crd"} {
		chart := &unstructured.Unstructured{}
		chart.SetGroupVersionKind(schema.GroupVersionKind{Group: "helm.cattle.io", Version: "v1", Kind: "HelmChart"})
		err := cleanup.kube.Get(ctx, client.ObjectKey{Namespace: "kube-system", Name: name}, chart)
		if err != nil {
			t.Logf("fixture diagnostic HelmChart kube-system/%s query failed: %s", name, fixtureDiagnosticError(err))
			continue
		}
		t.Logf("fixture diagnostic HelmChart kube-system/%s observedGeneration=%d conditions=%s",
			name, chart.GetGeneration(), fixtureHelmChartConditionSummary(chart))
	}
	jobs := &batchv1.JobList{}
	jobUIDs := make(map[types.UID]struct{})
	if err := cleanup.kube.List(ctx, jobs, client.InNamespace("kube-system")); err != nil {
		t.Logf("fixture diagnostic owned Helm Job query failed: %s", fixtureDiagnosticError(err))
	} else {
		for i := range jobs.Items {
			job := &jobs.Items[i]
			if !fixtureTraefikHelmJobName(job.Name) {
				continue
			}
			jobUIDs[job.UID] = struct{}{}
			t.Logf("fixture diagnostic Helm Job kube-system/%s active=%d succeeded=%d failed=%d conditions=%s",
				job.Name, job.Status.Active, job.Status.Succeeded, job.Status.Failed, fixtureJobConditionSummary(job.Status.Conditions))
		}
	}
	pods := &corev1.PodList{}
	if err := cleanup.kube.List(ctx, pods, client.InNamespace("kube-system")); err != nil {
		t.Logf("fixture diagnostic owned chart Pod query failed: %s", fixtureDiagnosticError(err))
		return
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if !fixtureTraefikChartPod(pod, jobUIDs) {
			continue
		}
		t.Logf("fixture diagnostic chart Pod kube-system/%s phase=%s reason=%s conditions=%s",
			pod.Name, safeFixtureDiagnosticToken(string(pod.Status.Phase)), safeFixtureDiagnosticToken(pod.Status.Reason), fixturePodConditionSummary(pod.Status.Conditions))
		for _, container := range pod.Spec.InitContainers {
			t.Logf("fixture diagnostic chart Pod container=%s image=%s readiness=%s",
				safeFixtureDiagnosticToken(container.Name), fixtureDiagnosticImage(container.Image), fixturePodContainerReadiness(pod.Status.InitContainerStatuses, container.Name))
		}
		for _, container := range pod.Spec.Containers {
			t.Logf("fixture diagnostic chart Pod container=%s image=%s readiness=%s",
				safeFixtureDiagnosticToken(container.Name), fixtureDiagnosticImage(container.Image), fixturePodContainerReadiness(pod.Status.ContainerStatuses, container.Name))
		}
	}
}

func fixtureHelmChartConditionSummary(chart *unstructured.Unstructured) string {
	conditions, found, err := unstructured.NestedSlice(chart.Object, "status", "conditions")
	if err != nil || !found || len(conditions) == 0 {
		return "none"
	}
	var summaries []string
	for _, item := range conditions {
		condition, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		summaries = append(summaries, fmt.Sprintf("%s:%s:%s",
			safeFixtureDiagnosticToken(fmt.Sprint(condition["type"])),
			safeFixtureDiagnosticToken(fmt.Sprint(condition["status"])),
			safeFixtureDiagnosticToken(fmt.Sprint(condition["reason"]))))
	}
	if len(summaries) == 0 {
		return "none"
	}
	return strings.Join(summaries, ",")
}

func fixtureJobConditionSummary(conditions []batchv1.JobCondition) string {
	if len(conditions) == 0 {
		return "none"
	}
	var summaries []string
	for _, condition := range conditions {
		summaries = append(summaries, fmt.Sprintf("%s:%s:%s",
			safeFixtureDiagnosticToken(string(condition.Type)),
			safeFixtureDiagnosticToken(string(condition.Status)),
			safeFixtureDiagnosticToken(condition.Reason)))
	}
	return strings.Join(summaries, ",")
}

func fixturePodConditionSummary(conditions []corev1.PodCondition) string {
	if len(conditions) == 0 {
		return "none"
	}
	var summaries []string
	for _, condition := range conditions {
		summaries = append(summaries, fmt.Sprintf("%s:%s:%s",
			safeFixtureDiagnosticToken(string(condition.Type)),
			safeFixtureDiagnosticToken(string(condition.Status)),
			safeFixtureDiagnosticToken(condition.Reason)))
	}
	return strings.Join(summaries, ",")
}

func fixtureTraefikHelmJobName(name string) bool {
	return strings.HasPrefix(name, "helm-install-traefik")
}

func fixtureTraefikChartPod(pod *corev1.Pod, jobUIDs map[types.UID]struct{}) bool {
	if pod.Labels["app.kubernetes.io/name"] == "traefik" || pod.Labels["app.kubernetes.io/instance"] == "traefik" {
		return true
	}
	for _, owner := range pod.OwnerReferences {
		if owner.Kind == "Job" {
			if _, ok := jobUIDs[owner.UID]; ok {
				return true
			}
		}
	}
	return false
}

func fixtureDiagnosticImage(image string) string {
	canonical := strings.TrimPrefix(image, "docker.io/")
	for _, approved := range []string{
		"rancher/k3s@sha256:ca7f37d993d82ef0dcdcfecb2e0e2618ea541dbaffc620c8cedebe01a82acd0d",
		"rancher/mirrored-library-traefik:3.7.13@sha256:" + pinnedTraefikDigest,
		"library/nginx@sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d",
		"rancher/klipper-helm:v0.13.3-build20260727",
		"rancher/klipper-lb:v0.4.17",
		"rancher/local-path-provisioner:v0.0.37",
		"rancher/mirrored-coredns-coredns:1.14.7",
		"rancher/mirrored-library-busybox:1.37.0",
		"rancher/mirrored-metrics-server:v0.9.0",
		"rancher/mirrored-pause:3.10.2",
	} {
		if canonical == approved {
			return canonical
		}
	}
	return "<unapproved-image-reference>"
}

func fixturePodContainerReadiness(statuses []corev1.ContainerStatus, name string) string {
	for _, status := range statuses {
		if status.Name != name {
			continue
		}
		state := "running"
		if status.State.Waiting != nil {
			state = "waiting:" + safeFixtureDiagnosticToken(status.State.Waiting.Reason)
		} else if status.State.Terminated != nil {
			state = fmt.Sprintf("terminated:%s:exit=%d", safeFixtureDiagnosticToken(status.State.Terminated.Reason), status.State.Terminated.ExitCode)
		}
		return fmt.Sprintf("ready=%t,restarts=%d,state=%s", status.Ready, status.RestartCount, state)
	}
	return "container-status-unreported"
}

func (cleanup *fixtureCleanup) removeTempRoot(t *testing.T) {
	t.Helper()
	ctx, cancel := cleanup.budget.tempCleanupContext()
	defer cancel()
	if _, err := executeFixtureCommand(ctx, "remove exact owned fixture temporary directory", fixtureTempCleanupCommandTimeout, "rm", "-rf", "--", cleanup.tempRoot); err != nil {
		t.Errorf("owned fixture temporary directory cleanup failed: %v", err)
	}
}

func cleanupDisposableDocker(t *testing.T, ctx context.Context, cleanup *fixtureCleanup) {
	t.Helper()
	docker, name, containerID := cleanup.docker, cleanup.containerName, cleanup.containerID
	cleanupOK := true
	if containerID == "" {
		ids, err := dockerLines(ctx, fixtureDockerCleanupCommandTimeout, docker, "container", "ls", "-aq", "--filter", "name=^/"+name+"$")
		if err != nil {
			t.Error("could not check for the exact fixture container after an incomplete Docker run")
			return
		}
		target, found := fixtureCleanupTarget(cleanup.containerAttempt, containerID, name, len(ids) != 0)
		if !found {
			t.Log("exact fixture container was not created; no container or anonymous volumes required cleanup")
			return
		}
		if target != name {
			t.Error("cleanup refused an unexpected container target")
			return
		}
		output, inspectErr := executeFixtureCommand(ctx, "recover full ID of exact fixture container during cleanup", fixtureDockerCleanupCommandTimeout, docker, "inspect", "--format", "{{.Id}}", name)
		if inspectErr != nil {
			t.Error("exact fixture container exists but its full ID could not be recovered")
			return
		}
		containerID = strings.TrimSpace(string(output))
		if containerID == "" {
			t.Error("exact fixture container exists but its full ID is empty")
			return
		}
	}

	if !cleanup.volumesCaptured {
		raw, err := executeFixtureCommand(ctx, "capture mounts from exact fixture container during cleanup", fixtureDockerCleanupCommandTimeout, docker, "inspect", "--format", "{{json .Mounts}}", containerID)
		if err != nil {
			t.Error("exact fixture container exists but its anonymous volume inventory could not be captured")
			cleanupOK = false
		} else {
			var mounts []fixtureMount
			if err := json.Unmarshal(raw, &mounts); err != nil {
				t.Error("exact fixture container mount inventory was malformed; anonymous volumes remain unverified")
				cleanupOK = false
			} else {
				volumes, valid := fixtureVolumeNames(mounts)
				if !valid {
					t.Error("exact fixture container mount inventory contained an unnamed volume; volume cleanup remains unverified")
					cleanupOK = false
				} else {
					cleanup.volumes = volumes
					cleanup.volumesCaptured = true
				}
			}
		}
	}

	if _, err := executeFixtureCommand(ctx, "remove exact fixture container and its anonymous volumes", fixtureDockerCleanupCommandTimeout, docker, "rm", "-f", "-v", containerID); err != nil {
		t.Errorf("fixture cleanup command failed: %v", err)
		cleanupOK = false
	}
	remaining, err := dockerLines(ctx, fixtureDockerCleanupCommandTimeout, docker, "container", "ls", "-aq", "--filter", "id="+containerID)
	if err != nil {
		t.Error("could not verify removal of the test-owned Docker container")
		cleanupOK = false
	} else if len(remaining) != 0 {
		t.Error("test-owned Docker container remains after cleanup")
		cleanupOK = false
	}

	if !cleanup.volumesCaptured {
		t.Error("anonymous fixture volumes could not be inventoried; volume cleanup could not be independently verified")
		cleanupOK = false
	} else if len(cleanup.volumes) > 0 {
		remainingVolumes, err := listExactVolumes(ctx, fixtureDockerCleanupCommandTimeout, docker, cleanup.volumes)
		if err != nil {
			t.Error("could not verify removal of captured fixture volumes")
			cleanupOK = false
		} else if len(remainingVolumes) > 0 {
			args := append([]string{"volume", "rm"}, remainingVolumes...)
			if _, err := executeFixtureCommand(ctx, "remove only captured fixture volumes", fixtureDockerCleanupCommandTimeout, docker, args...); err != nil {
				t.Errorf("fixture volume cleanup command failed: %v", err)
				cleanupOK = false
			}
			remainingVolumes, err = listExactVolumes(ctx, fixtureDockerCleanupCommandTimeout, docker, cleanup.volumes)
			if err != nil {
				t.Error("could not verify cleanup of captured fixture volumes")
				cleanupOK = false
			} else if len(remainingVolumes) > 0 {
				t.Errorf("%d captured anonymous fixture volume(s) remain after cleanup", len(remainingVolumes))
				cleanupOK = false
			}
		}
	}
	if cleanupOK {
		t.Logf("scoped Docker cleanup verified: exact owned container absent and %d captured anonymous volumes absent", len(cleanup.volumes))
	}
}

func listExactVolumes(ctx context.Context, timeout time.Duration, docker string, volumes []string) ([]string, error) {
	args := []string{"volume", "ls", "--format", "{{.Name}}"}
	for _, volume := range volumes {
		args = append(args, "--filter", "name="+volume)
	}
	found, err := dockerLines(ctx, timeout, docker, args...)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]struct{}, len(volumes))
	for _, volume := range volumes {
		owned[volume] = struct{}{}
	}
	var remaining []string
	for _, volume := range found {
		if _, ok := owned[volume]; ok {
			remaining = append(remaining, volume)
		}
	}
	return remaining, nil
}

func cleanupFixtureImageTag(t *testing.T, ctx context.Context, docker, image string) {
	t.Helper()
	remaining, err := dockerLines(ctx, fixtureDockerCleanupCommandTimeout, docker, "image", "ls", "--format", "{{.Repository}}:{{.Tag}}", "--filter", "reference="+image)
	if err != nil {
		t.Error("could not check the exact temporary image tag during cleanup")
		return
	}
	found := false
	for _, tag := range remaining {
		found = found || tag == image
	}
	if !found {
		return
	}
	if _, err := executeFixtureCommand(ctx, "remove exact temporary image tag", fixtureDockerCleanupCommandTimeout, docker, "image", "rm", image); err != nil {
		t.Errorf("temporary image tag cleanup failed: %v", err)
	}
	remaining, err = dockerLines(ctx, fixtureDockerCleanupCommandTimeout, docker, "image", "ls", "--format", "{{.Repository}}:{{.Tag}}", "--filter", "reference="+image)
	if err != nil {
		t.Error("could not verify removal of the exact temporary image tag")
		return
	}
	for _, tag := range remaining {
		if tag == image {
			t.Error("test-owned temporary image tag remains after cleanup")
		}
	}
}
func waitFor(t *testing.T, parent context.Context, timeout time.Duration, what string, predicate func(context.Context) bool) {
	t.Helper()
	if err := waitUntil(parent, timeout, predicate); err != nil {
		t.Fatalf("fixture execution ended while waiting for %s: %v", what, err)
	}
}

func waitUntil(parent context.Context, timeout time.Duration, predicate func(context.Context) bool) error {
	ctx, cancel := withBoundedTimeout(parent, timeout)
	defer cancel()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if predicate(ctx) {
			return nil
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func waitHTTP(ctx context.Context, t *testing.T, client *http.Client, target string, matches func(*http.Response, []byte) bool) *http.Response {
	t.Helper()
	waitCtx, cancel := withBoundedTimeout(ctx, 60*time.Second)
	defer cancel()
	for waitCtx.Err() == nil {
		request, err := http.NewRequestWithContext(waitCtx, http.MethodGet, target, nil)
		if err != nil {
			t.Fatal("could not create bounded fixture HTTP request")
		}
		response, err := client.Do(request)
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
			_ = response.Body.Close()
			if readErr == nil {
				response.Body = io.NopCloser(bytes.NewReader(body))
				if matches(response, body) {
					return response
				}
			}
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-waitCtx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	t.Fatalf("fixture execution ended while waiting for expected response from isolated Traefik: %v", waitCtx.Err())
	return nil
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("could not allocate synthetic local port")
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return fmt.Sprint(port)
}
func int32Pointer(value int32) *int32    { return &value }
func stringPointer(value string) *string { return &value }
func metav1Object(namespace, name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Namespace: namespace, Name: name}
}

func writeFixtureKubeconfig(t *testing.T, dir string, raw []byte, apiPort string) string {
	t.Helper()
	config, err := clientcmd.Load(raw)
	if err != nil {
		t.Fatal("isolated kubeconfig could not be decoded")
	}
	for _, cluster := range config.Clusters {
		cluster.Server = "https://127.0.0.1:" + apiPort
	}
	encoded, err := clientcmd.Write(*config)
	if err != nil {
		t.Fatal("isolated kubeconfig could not be serialized")
	}
	path := filepath.Join(dir, "isolated-kubeconfig")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal("isolated kubeconfig could not be stored privately")
	}
	return path
}

func applyFixtureCRDs(ctx context.Context, t *testing.T, kubectl, kubeconfig string) error {
	t.Helper()
	for _, path := range []string{filepath.Join("..", "..", "config", "crd", "bases", "paas.mhmirzaei.ir_applications.yaml")} {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("required test fixture absent")
		}
		if _, err := executeFixtureCommand(ctx, "apply Application CRD to isolated cluster", fixtureCommandTimeout, kubectl, "--kubeconfig", kubeconfig, "apply", "-f", path); err != nil {
			return err
		}
	}
	return nil
}

func waitTraefikImage(t *testing.T, ctx context.Context, kube client.Client) (string, string) {
	t.Helper()
	var image, imageID string
	waitFor(t, ctx, 3*time.Minute, "running Traefik Pod and resolved image", func(ctx context.Context) bool {
		pods := &corev1.PodList{}
		if kube.List(ctx, pods, client.InNamespace("kube-system")) != nil {
			return false
		}
		for _, pod := range pods.Items {
			for _, container := range pod.Spec.Containers {
				if !strings.Contains(container.Image, "traefik") {
					continue
				}
				for _, status := range pod.Status.ContainerStatuses {
					if status.Name == container.Name && status.Ready && status.ImageID != "" {
						image, imageID = container.Image, status.ImageID
						return true
					}
				}
			}
		}
		return false
	})
	return image, imageID
}

func writeSyntheticCertificates(t *testing.T, _ string) ([]byte, []byte, []byte) {
	t.Helper()
	now := time.Now()
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("synthetic CA key generation failed")
	}
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "PaaS isolated fixture CA"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal("synthetic CA certificate generation failed")
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal("synthetic CA certificate parsing failed")
	}
	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("synthetic app key generation failed")
	}
	appTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "app.example.test"},
		DNSNames: []string{"app.example.test"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	appDER, err := x509.CreateCertificate(rand.Reader, appTemplate, ca, &appKey.PublicKey, caKey)
	if err != nil {
		t.Fatal("synthetic app certificate generation failed")
	}
	keyDER := x509.MarshalPKCS1PrivateKey(appKey)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: appDER}),
		pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: keyDER})
}

func writeCertificate(t *testing.T, dir, certName, keyName, hostname string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("synthetic webhook key generation failed")
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: hostname},
		DNSNames: []string{hostname}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal("synthetic webhook certificate generation failed")
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	for name, value := range map[string][]byte{certName: certPEM, keyName: keyPEM} {
		if err := os.WriteFile(filepath.Join(dir, name), value, 0o600); err != nil {
			t.Fatal("synthetic webhook certificate fixture could not be written")
		}
	}
}

func installSyntheticTraefikTLS(ctx context.Context, t *testing.T, kube client.Client, kubectl, kubeconfig, tempRoot string, certPEM, keyPEM []byte) error {
	t.Helper()
	secret := &corev1.Secret{ObjectMeta: metav1Object("kube-system", "https-fixture-default-cert"), Type: corev1.SecretTypeTLS, Data: map[string][]byte{corev1.TLSCertKey: certPEM, corev1.TLSPrivateKeyKey: keyPEM}}
	if err := kube.Create(ctx, secret); err != nil {
		return err
	}
	store := `apiVersion: traefik.io/v1alpha1
kind: TLSStore
metadata:
  name: default
  namespace: kube-system
spec:
  defaultCertificate:
    secretName: https-fixture-default-cert
`
	path := filepath.Join(tempRoot, "tls-store.yaml")
	if err := os.WriteFile(path, []byte(store), 0o600); err != nil {
		return err
	}
	if _, err := executeFixtureCommand(ctx, "apply synthetic TLSStore fixture to isolated cluster", fixtureCommandTimeout, kubectl, "--kubeconfig", kubeconfig, "apply", "-f", path); err != nil {
		return err
	}
	return nil
}

func createFixtureNamespaceAndClass(ctx context.Context, t *testing.T, kube client.Client) error {
	t.Helper()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "https-fixture"}}
	if err := kube.Create(ctx, ns); err != nil {
		return err
	}
	class := &networkingv1.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: "edge-fixture"}, Spec: networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"}}
	return kube.Create(ctx, class)
}

func fixtureReady(ctx context.Context, kube client.Client, app *paasv1alpha1.Application, resolver, httpEntry, httpsEntry string) bool {
	current := &paasv1alpha1.Application{}
	if kube.Get(ctx, client.ObjectKeyFromObject(app), current) != nil || current.UID != app.UID {
		return false
	}
	deployments := &appsv1.DeploymentList{}
	ingresses := &networkingv1.IngressList{}
	if kube.List(ctx, deployments, client.InNamespace(app.Namespace)) != nil || kube.List(ctx, ingresses, client.InNamespace(app.Namespace)) != nil {
		return false
	}
	ownedDeployment, ownedHTTP, ownedHTTPS := false, false, false
	for i := range deployments.Items {
		if fixtureControlledBy(&deployments.Items[i], app) && deployments.Items[i].Status.AvailableReplicas == 1 &&
			len(deployments.Items[i].Spec.Template.Spec.Containers) == 1 &&
			deployments.Items[i].Spec.Template.Spec.Containers[0].Image == app.Spec.Image &&
			deployments.Items[i].Spec.Template.Spec.Containers[0].ImagePullPolicy == corev1.PullIfNotPresent {
			ownedDeployment = true
		}
	}
	for i := range ingresses.Items {
		ing := &ingresses.Items[i]
		if !fixtureControlledBy(ing, app) {
			continue
		}
		switch ing.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] {
		case httpEntry:
			ownedHTTP = true
		case httpsEntry:
			ownedHTTPS = ing.Annotations["traefik.ingress.kubernetes.io/router.tls"] == "true" &&
				ing.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] == resolver
		}
	}
	middlewareList := &unstructured.UnstructuredList{}
	middlewareList.SetGroupVersionKind(schema.GroupVersionKind{Group: "traefik.io", Version: "v1alpha1", Kind: "MiddlewareList"})
	if err := kube.List(ctx, middlewareList, client.InNamespace(app.Namespace)); err != nil {
		return false
	}
	ownedMiddleware := false
	for i := range middlewareList.Items {
		if fixtureControlledBy(&middlewareList.Items[i], app) {
			ownedMiddleware = true
		}
	}
	return ownedDeployment && ownedHTTP && ownedHTTPS && ownedMiddleware
}

func backendReady(ctx context.Context, kube client.Client, app *paasv1alpha1.Application) bool {
	deployments := &appsv1.DeploymentList{}
	services := &corev1.ServiceList{}
	if kube.List(ctx, deployments, client.InNamespace(app.Namespace)) != nil ||
		kube.List(ctx, services, client.InNamespace(app.Namespace)) != nil {
		return false
	}
	for i := range deployments.Items {
		d := &deployments.Items[i]
		if !fixtureControlledBy(d, app) || d.Status.AvailableReplicas != 1 {
			continue
		}
		pods := &corev1.PodList{}
		if kube.List(ctx, pods, client.InNamespace(app.Namespace), client.MatchingLabels(d.Spec.Selector.MatchLabels)) != nil {
			return false
		}
		for _, pod := range pods.Items {
			if pod.Status.Phase == corev1.PodRunning && pod.Status.PodIP != "" {
				for _, service := range services.Items {
					if !fixtureControlledBy(&service, app) || len(service.Spec.Selector) == 0 {
						continue
					}
					matches := true
					for key, value := range service.Spec.Selector {
						matches = matches && pod.Labels[key] == value
					}
					if !matches {
						continue
					}
					slices := &discoveryv1.EndpointSliceList{}
					if kube.List(ctx, slices, client.InNamespace(app.Namespace), client.MatchingLabels{discoveryv1.LabelServiceName: service.Name}) != nil {
						continue
					}
					for _, slice := range slices.Items {
						for _, endpoint := range slice.Endpoints {
							if endpoint.TargetRef != nil && endpoint.TargetRef.UID == pod.UID &&
								endpoint.Conditions.Ready != nil && *endpoint.Conditions.Ready {
								return true
							}
						}
					}
				}
			}
		}
	}
	return false
}

func assertTraefikEffectiveResources(t *testing.T, ctx context.Context, kube client.Client, app *paasv1alpha1.Application) {
	t.Helper()
	httpIngress, httpsIngress := 0, 0
	ingresses := &networkingv1.IngressList{}
	if err := kube.List(ctx, ingresses, client.InNamespace(app.Namespace)); err != nil {
		t.Fatal("production Ingress resources could not be read")
	}
	for i := range ingresses.Items {
		ing := &ingresses.Items[i]
		if !fixtureControlledBy(ing, app) {
			continue
		}
		if ing.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] == "clear" {
			httpIngress++
			if ing.Annotations["traefik.ingress.kubernetes.io/router.middlewares"] == "" ||
				(ing.Spec.TLS != nil && len(ing.Spec.TLS) > 0) {
				t.Error("HTTP redirect Ingress has no production Middleware reference")
			}
		}
		if ing.Annotations["traefik.ingress.kubernetes.io/router.entrypoints"] == "secure" &&
			ing.Annotations["traefik.ingress.kubernetes.io/router.tls.certresolver"] == "fixture" {
			httpsIngress++
			if ing.Spec.TLS == nil || len(ing.Spec.TLS) != 1 || len(ing.Spec.TLS[0].Hosts) != 1 ||
				ing.Spec.TLS[0].Hosts[0] != "app.example.test" || ing.Spec.TLS[0].SecretName != "" {
				t.Error("HTTPS Ingress TLS host or SecretName contract differs from production")
			}
		}
	}
	if httpIngress != 1 || httpsIngress != 1 {
		t.Errorf("effective production Ingresses HTTP=%d HTTPS=%d; want one of each", httpIngress, httpsIngress)
	}
}

func fixtureControlledBy(object metav1.Object, owner *paasv1alpha1.Application) bool {
	ref := metav1.GetControllerOf(object)
	return ref != nil && ref.Kind == "Application" && ref.Name == owner.Name &&
		ref.UID == owner.UID && object.GetNamespace() == owner.Namespace
}

func deleteFixtureApplication(t *testing.T, parent context.Context, kube client.Client, app *paasv1alpha1.Application, uid types.UID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, fixtureApplicationCleanupLimit)
	defer cancel()
	current := &paasv1alpha1.Application{}
	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), current); err != nil {
		t.Errorf("initial Application read failed before deliberate cleanup; GC was not checked")
		return
	}
	if current.UID != uid {
		t.Error("Application UID changed; refusing cleanup of a non-fixture object")
		return
	}
	if err := kube.Delete(ctx, current, client.Preconditions{UID: &uid}); err != nil {
		t.Error("created fixture Application cleanup failed")
		return
	}
	for {
		if ctx.Err() != nil {
			t.Errorf("cleanup budget ended before Application GC could be verified: %v", ctx.Err())
			return
		}
		list := &networkingv1.IngressList{}
		middlewares := &unstructured.UnstructuredList{}
		middlewares.SetGroupVersionKind(schema.GroupVersionKind{Group: "traefik.io", Version: "v1alpha1", Kind: "MiddlewareList"})
		if err := kube.List(ctx, list, client.InNamespace(app.Namespace)); err != nil {
			t.Errorf("owned Ingress GC query failed; GC was not verified")
			return
		}
		if err := kube.List(ctx, middlewares, client.InNamespace(app.Namespace)); err != nil {
			t.Errorf("owned Middleware GC query failed; GC was not verified")
			return
		}
		class := &networkingv1.IngressClass{}
		if err := kube.Get(ctx, client.ObjectKey{Name: "edge-fixture"}, class); err != nil {
			t.Errorf("external fixture IngressClass preservation query failed")
			return
		}
		cert := &corev1.Secret{}
		if err := kube.Get(ctx, client.ObjectKey{Namespace: "kube-system", Name: "https-fixture-default-cert"}, cert); err != nil {
			t.Errorf("external synthetic TLS Secret preservation query failed")
			return
		}

		foundOwned := false
		for i := range list.Items {
			foundOwned = foundOwned || fixtureControlledBy(&list.Items[i], app)
		}
		for i := range middlewares.Items {
			foundOwned = foundOwned || fixtureControlledBy(&middlewares.Items[i], app)
		}
		if !foundOwned {
			t.Log("Application GC assertions executed and passed: owned Ingress/Middleware absent; external IngressClass/TLS Secret preserved")
			return
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			t.Errorf("cleanup budget ended before Application GC could be verified: %v", ctx.Err())
			return
		case <-timer.C:
		}
	}
}

func readAndClose(t *testing.T, response *http.Response) []byte {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		t.Fatal("bounded synthetic HTTP response could not be read")
	}
	return body
}
