//go:build integration && k3s

package acceptance

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

const liveNamespace = "phase1-acceptance"

type liveHarness struct {
	ctx          context.Context
	config       *rest.Config
	kube         client.Client
	contextName  string
	runtimeImage string
	httpClient   *http.Client
	forwarding   bool
	forwardErr   error
	captureDir   string
	runID        string
}
type liveExecution struct {
	app         *paasv1alpha1.Application
	deployment  *appsv1.Deployment
	pod         *corev1.Pod
	service     *corev1.Service
	ingress     *networkingv1.Ingress
	imageDigest string
}

func TestRunPhase1AcceptanceOnTheExplicitlyAuthorizedLocalK3sTarget(t *testing.T) {
	h := newLiveHarness(t)
	for _, contract := range phase1Samples {
		t.Run("HTTP "+contract.Name, func(t *testing.T) {
			raw := readAcceptanceSample(t, contract)
			payload, err := yaml.YAMLToJSON(raw)
			if err != nil {
				t.Fatal("delivered sample JSON conversion failed")
			}
			var requested paasv1alpha1.Application
			if err := json.Unmarshal(payload, &requested); err != nil {
				t.Fatal("delivered sample could not be decoded")
			}
			app := h.createApplication(t, &requested, payload)
			execution := h.ready(t, app, 3*time.Minute)
			body, status, err := h.fetch(t, "http://"+contract.Domain+"/")
			if err != nil {
				t.Fatal("domain HTTP request through Traefik failed")
			}
			if status != http.StatusOK {
				t.Fatalf("domain HTTP status=%d; want 200", status)
			}
			if len(body) == 0 {
				t.Fatal("application page is empty")
			}
			if contract.Name == "nginx" && !bytes.Contains(body, []byte("Welcome to nginx!")) {
				t.Error("nginx did not return its default page")
			}
			if contract.Name != "nginx" && bytes.Contains(body, []byte("Welcome to nginx!")) {
				t.Error("sample returned the nginx default page rather than its own application page")
			}
			h.capture(t, contract.Name+".html", body)
			shape := "text page"
			lower := bytes.ToLower(body)
			if bytes.Contains(lower, []byte("<html")) || bytes.Contains(lower, []byte("<!doctype html")) {
				shape = "HTML page"
			} else if json.Valid(body) {
				shape = "JSON page"
			}
			t.Logf("%s: HTTP %d, %d bytes, %s; current owned Ingress/Service/Pod backend verified; image %s", contract.Name, status, len(body), shape, execution.imageDigest)
		})
	}
	t.Run("runtime networking transitions", func(t *testing.T) {
		app := h.runtimeApplication(t, "network", nil, nil)
		h.ready(t, app, 2*time.Minute)
		h.update(t, app, func(current *paasv1alpha1.Application) { port := int32(8080); current.Spec.Port = &port })
		h.ready(t, app, 2*time.Minute)
		domain := app.Name + ".local"
		h.update(t, app, func(current *paasv1alpha1.Application) { current.Spec.Domain = &domain })
		h.ready(t, app, 2*time.Minute)
		h.runtimeValues(t, "http://"+domain+"/")
		h.update(t, app, func(current *paasv1alpha1.Application) { current.Spec.Domain = nil })
		h.ready(t, app, 2*time.Minute)
		h.update(t, app, func(current *paasv1alpha1.Application) { current.Spec.Port = nil })
		h.ready(t, app, 2*time.Minute)
		t.Log("no-network process and Service/Ingress add/remove transitions passed; Deployment remained running")
	})
	t.Run("runtime environment and isolated base overwrite", func(t *testing.T) { h.environmentScenario(t) })
}

func newLiveHarness(t *testing.T) *liveHarness {
	t.Helper()
	ctrl.SetLogger(logr.Discard())
	name := os.Getenv("PHASE1_K3S_CONTEXT")
	expectedImage := os.Getenv("PHASE1_OPERATOR_IMAGE")
	if name == "" || expectedImage == "" {
		t.Fatal("explicit PHASE1_K3S_CONTEXT and PHASE1_OPERATOR_IMAGE are required")
	}
	source := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{CurrentContext: name})
	cfg, err := source.ClientConfig()
	if err != nil {
		t.Fatal("explicit local target configuration unavailable")
	}
	endpoint, err := url.Parse(cfg.Host)
	if err != nil || (endpoint.Hostname() != "localhost" && endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "::1") {
		t.Fatal("live acceptance requires an explicitly selected loopback local target")
	}
	cfg.Timeout = 15 * time.Second
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		t.Fatal("target HTTP client setup failed")
	}
	response, err := httpClient.Get(strings.TrimRight(cfg.Host, "/") + "/version")
	if err != nil {
		t.Fatal("target version request failed")
	}
	defer response.Body.Close()
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&version) != nil || version.GitVersion != "v1.37.1+k3s1" {
		t.Fatal("target differs from the approved local k3s research version")
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme, discoveryv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal("acceptance API scheme registration failed")
		}
	}
	kube, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("target API client setup failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &liveHarness{ctx: ctx, config: cfg, kube: kube, contextName: name, runtimeImage: os.Getenv("PHASE1_RUNTIME_IMAGE"), captureDir: os.Getenv("PHASE1_CAPTURE_DIR")}
	var runID [3]byte
	if _, err := rand.Read(runID[:]); err != nil {
		t.Fatal("synthetic run identity could not be generated")
	}
	h.runID = hex.EncodeToString(runID[:])
	var nodes corev1.NodeList
	if kube.List(ctx, &nodes) != nil || len(nodes.Items) == 0 {
		t.Fatal("target nodes could not be assessed")
	}
	for _, node := range nodes.Items {
		if node.Status.NodeInfo.Architecture != "arm64" || node.Status.NodeInfo.OperatingSystem != "linux" || node.Status.NodeInfo.KubeletVersion != "v1.37.1+k3s1" {
			t.Fatal("node platform/version differs from approved local test target")
		}
	}
	for _, namespace := range []string{liveNamespace, "phase1-secondary", "operator-example"} {
		var ns corev1.Namespace
		if kube.Get(ctx, client.ObjectKey{Name: namespace}, &ns) != nil || ns.Status.Phase != corev1.NamespaceActive || ns.DeletionTimestamp != nil {
			t.Fatal("an installation target namespace is absent or not active")
		}
	}
	var operator appsv1.Deployment
	if kube.Get(ctx, client.ObjectKey{Namespace: "paas-system", Name: "operator"}, &operator) != nil || operator.Spec.Template.Spec.ServiceAccountName != "operator" || len(operator.Spec.Template.Spec.Containers) != 1 || operator.Spec.Template.Spec.Containers[0].Image != expectedImage || operator.Status.ObservedGeneration < operator.Generation || operator.Status.AvailableReplicas != 1 || operator.Status.UpdatedReplicas != 1 {
		t.Fatal("matching packaged Operator is not available using its runtime ServiceAccount")
	}
	t.Log("target Kubernetes v1.37.1+k3s1 linux/arm64; installed Operator image setting and ServiceAccount verified")
	return h
}

func (h *liveHarness) poll(t *testing.T, label string, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", label)
		case <-ticker.C:
		case <-h.ctx.Done():
			t.Fatal("acceptance context ended")
		}
	}
}
func (h *liveHarness) createApplication(t *testing.T, requested *paasv1alpha1.Application, rawPayload ...[]byte) *paasv1alpha1.Application {
	t.Helper()
	app := requested.DeepCopy()
	app.TypeMeta = metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"}
	var err error
	alreadyExists := false
	if len(rawPayload) > 0 {
		rawClient, setupErr := rest.HTTPClientFor(h.config)
		if setupErr != nil {
			t.Fatal("sample submission client setup failed")
		}
		request, setupErr := http.NewRequestWithContext(h.ctx, http.MethodPost, strings.TrimRight(h.config.Host, "/")+"/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/"+app.Namespace+"/applications", bytes.NewReader(rawPayload[0]))
		if setupErr != nil {
			t.Fatal("sample submission request setup failed")
		}
		request.Header.Set("Content-Type", "application/json")
		response, requestErr := rawClient.Do(request)
		if requestErr != nil {
			t.Fatal("sample submission request failed")
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		response.Body.Close()
		alreadyExists = response.StatusCode == http.StatusConflict
		if !alreadyExists && (response.StatusCode != http.StatusCreated || readErr != nil || json.Unmarshal(body, app) != nil) {
			t.Fatalf("delivered file submission HTTP %d", response.StatusCode)
		}
	} else {
		err = h.kube.Create(h.ctx, app)
		alreadyExists = apierrors.IsAlreadyExists(err)
	}
	if alreadyExists {
		var existing paasv1alpha1.Application
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(app), &existing) != nil || !apiequality.Semantic.DeepEqual(existing.Spec, requested.Spec) {
			t.Fatal("existing sample differs from the inspected fixture; left unchanged")
		}
		return &existing
	}
	if err != nil {
		t.Fatalf("Application submission failed (%T)", err)
	}
	if !apiequality.Semantic.DeepEqual(app.Spec, requested.Spec) {
		t.Fatal("persisted Spec differs from the submitted fixture")
	}
	if app.UID == "" {
		t.Fatal("created Application has no UID")
	}
	uid := app.UID
	key := client.ObjectKeyFromObject(app)
	t.Cleanup(func() {
		current := &paasv1alpha1.Application{}
		err := h.kube.Get(h.ctx, key, current)
		if apierrors.IsNotFound(err) {
			return
		}
		if err != nil || current.UID != uid {
			t.Error("Application cleanup UID could not be confirmed; left unchanged")
			return
		}
		if err := h.kube.Delete(h.ctx, current, client.Preconditions{UID: &uid}); err != nil && !apierrors.IsNotFound(err) {
			t.Error("created Application cleanup failed")
		}
	})
	return app
}
func (h *liveHarness) update(t *testing.T, app *paasv1alpha1.Application, change func(*paasv1alpha1.Application)) {
	t.Helper()
	uid := app.UID
	if h.kube.Get(h.ctx, client.ObjectKeyFromObject(app), app) != nil || app.UID != uid {
		t.Fatal("Application update UID could not be confirmed")
	}
	before := app.DeepCopy()
	change(app)
	if err := h.kube.Patch(h.ctx, app, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		t.Fatalf("valid Application update failed (%s)", liveAPIErrorSummary(err))
	}
}
func (h *liveHarness) ready(t *testing.T, app *paasv1alpha1.Application, timeout time.Duration) liveExecution {
	t.Helper()
	var result liveExecution
	h.poll(t, "latest-Spec readiness and current owned routing", timeout, func() bool { var ok bool; result, ok = h.observe(app); return ok })
	return result
}
func controlledBy(object metav1.Object, kind string, owner metav1.Object) bool {
	ref := metav1.GetControllerOf(object)
	return ref != nil && ref.Kind == kind && ref.Name == owner.GetName() && ref.UID == owner.GetUID() && object.GetNamespace() == owner.GetNamespace()
}

func (h *liveHarness) observe(requested *paasv1alpha1.Application) (liveExecution, bool) {
	result := liveExecution{}
	app := &paasv1alpha1.Application{}
	if h.kube.Get(h.ctx, client.ObjectKeyFromObject(requested), app) != nil || app.UID != requested.UID || app.DeletionTimestamp != nil {
		return result, false
	}
	result.app = app
	condition := meta.FindStatusCondition(app.Status.Conditions, "Ready")
	if condition == nil || condition.Status != metav1.ConditionTrue || condition.ObservedGeneration != app.Generation || app.Status.ObservedGeneration != app.Generation {
		return result, false
	}
	var deployments appsv1.DeploymentList
	if h.kube.List(h.ctx, &deployments, client.InNamespace(app.Namespace)) != nil {
		return result, false
	}
	for i := range deployments.Items {
		d := &deployments.Items[i]
		if controlledBy(d, "Application", app) {
			if result.deployment != nil {
				return result, false
			}
			result.deployment = d.DeepCopy()
		}
	}
	d := result.deployment
	if d == nil || d.DeletionTimestamp != nil || d.Spec.Selector == nil || d.Spec.Replicas == nil || *d.Spec.Replicas != 1 || d.Spec.MinReadySeconds != 10 || d.Status.ObservedGeneration < d.Generation || d.Status.Replicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.ReadyReplicas != 1 || d.Status.AvailableReplicas != 1 || len(d.Spec.Template.Spec.Containers) != 1 || d.Spec.Template.Spec.RestartPolicy != corev1.RestartPolicyAlways || d.Spec.Template.Spec.Containers[0].Image != app.Spec.Image {
		return result, false
	}
	for name, value := range map[corev1.ResourceName]string{corev1.ResourceCPU: app.Spec.Resources.CPU, corev1.ResourceMemory: app.Spec.Resources.Memory} {
		want, err := resource.ParseQuantity(value)
		if err != nil {
			return result, false
		}
		r, l := d.Spec.Template.Spec.Containers[0].Resources.Requests[name], d.Spec.Template.Spec.Containers[0].Resources.Limits[name]
		if r.Cmp(want) != 0 || l.Cmp(want) != 0 {
			return result, false
		}
	}
	var pods corev1.PodList
	if h.kube.List(h.ctx, &pods, client.InNamespace(app.Namespace), client.MatchingLabels(d.Spec.Selector.MatchLabels)) != nil {
		return result, false
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		rsOwner := metav1.GetControllerOf(pod)
		if pod.DeletionTimestamp != nil || rsOwner == nil || rsOwner.Kind != "ReplicaSet" || pod.Status.Phase != corev1.PodRunning {
			continue
		}
		var rs appsv1.ReplicaSet
		if h.kube.Get(h.ctx, client.ObjectKey{Namespace: pod.Namespace, Name: rsOwner.Name}, &rs) != nil || rs.UID != rsOwner.UID || !controlledBy(&rs, "Deployment", d) {
			continue
		}
		got, want := rs.Spec.Template.DeepCopy(), d.Spec.Template.DeepCopy()
		delete(got.Labels, "pod-template-hash")
		delete(want.Labels, "pod-template-hash")
		if !apiequality.Semantic.DeepEqual(got, want) {
			continue
		}
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name == "application" && status.Ready && status.State.Running != nil {
				digest := regexp.MustCompile(`sha256:[a-f0-9]{64}`).FindString(status.ImageID)
				if digest != "" {
					result.pod = pod.DeepCopy()
					result.imageDigest = digest
				}
			}
		}
	}
	if result.pod == nil {
		return result, false
	}
	var services corev1.ServiceList
	var ingresses networkingv1.IngressList
	if h.kube.List(h.ctx, &services, client.InNamespace(app.Namespace)) != nil || h.kube.List(h.ctx, &ingresses, client.InNamespace(app.Namespace)) != nil {
		return result, false
	}
	for i := range services.Items {
		if controlledBy(&services.Items[i], "Application", app) {
			if result.service != nil {
				return result, false
			}
			result.service = services.Items[i].DeepCopy()
		}
	}
	for i := range ingresses.Items {
		if controlledBy(&ingresses.Items[i], "Application", app) {
			if result.ingress != nil {
				return result, false
			}
			result.ingress = ingresses.Items[i].DeepCopy()
		}
	}
	if app.Spec.Port == nil {
		return result, result.service == nil && result.ingress == nil && len(d.Spec.Template.Spec.Containers[0].Ports) == 0
	}
	service := result.service
	if service == nil || service.DeletionTimestamp != nil || service.Spec.Type != corev1.ServiceTypeClusterIP || len(service.Spec.Ports) != 1 || service.Spec.Ports[0].Port != *app.Spec.Port || service.Spec.Ports[0].TargetPort.IntVal != *app.Spec.Port || len(service.Spec.Selector) == 0 {
		return result, false
	}
	for key, value := range service.Spec.Selector {
		if result.pod.Labels[key] != value {
			return result, false
		}
	}
	var slices discoveryv1.EndpointSliceList
	if h.kube.List(h.ctx, &slices, client.InNamespace(app.Namespace), client.MatchingLabels{discoveryv1.LabelServiceName: service.Name}) != nil {
		return result, false
	}
	endpointReady := false
	for _, slice := range slices.Items {
		for _, endpoint := range slice.Endpoints {
			if endpoint.TargetRef != nil && endpoint.TargetRef.UID == result.pod.UID && endpoint.Conditions.Ready != nil && *endpoint.Conditions.Ready {
				endpointReady = true
			}
		}
	}
	if !endpointReady {
		return result, false
	}
	if app.Spec.Domain == nil || *app.Spec.Domain == "" {
		return result, result.ingress == nil
	}
	ingress := result.ingress
	if ingress == nil || ingress.DeletionTimestamp != nil || ingress.Spec.IngressClassName == nil || *ingress.Spec.IngressClassName != "traefik" || len(ingress.Spec.Rules) != 1 || ingress.Spec.Rules[0].Host != *app.Spec.Domain || ingress.Spec.Rules[0].HTTP == nil || len(ingress.Spec.Rules[0].HTTP.Paths) != 1 {
		return result, false
	}
	path := ingress.Spec.Rules[0].HTTP.Paths[0]
	if path.Path != "/" || path.PathType == nil || *path.PathType != networkingv1.PathTypePrefix || path.Backend.Service == nil || path.Backend.Service.Name != service.Name || path.Backend.Service.Port.Number != *app.Spec.Port {
		return result, false
	}
	return result, true
}

func (h *liveHarness) fetch(t *testing.T, domainURL string) ([]byte, int, error) {
	t.Helper()
	if !h.forwarding {
		h.forwarding = true
		command := exec.CommandContext(h.ctx, "kubectl", "--context", h.contextName, "-n", "kube-system", "port-forward", "service/traefik", "0:80", "--address=127.0.0.1")
		stdout, err := command.StdoutPipe()
		if err != nil {
			h.forwardErr = errors.New("Traefik forwarding setup failed")
		} else if err = command.Start(); err != nil {
			h.forwardErr = errors.New("Traefik forwarding unavailable")
		} else {
			address := make(chan string, 1)
			done := make(chan error, 1)
			go func() {
				scanner := bufio.NewScanner(stdout)
				for scanner.Scan() {
					line := scanner.Text()
					prefix := "Forwarding from 127.0.0.1:"
					if strings.HasPrefix(line, prefix) {
						port := strings.SplitN(strings.TrimPrefix(line, prefix), " ", 2)[0]
						select {
						case address <- net.JoinHostPort("127.0.0.1", port):
						default:
						}
					}
				}
			}()
			go func() { done <- command.Wait() }()
			select {
			case endpoint := <-address:
				transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, endpoint)
				}}
				h.httpClient = &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			case <-done:
				h.forwardErr = errors.New("Traefik forwarding failed")
			case <-time.After(15 * time.Second):
				h.forwardErr = errors.New("Traefik forwarding readiness timed out")
			}
		}
	}
	if h.forwardErr != nil {
		return nil, 0, h.forwardErr
	}
	response, err := h.httpClient.Get(domainURL)
	if err != nil {
		return nil, 0, errors.New("domain HTTP request failed")
	}
	defer response.Body.Close()
	const maximum = 2 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil || len(body) > maximum {
		return nil, response.StatusCode, errors.New("application response exceeded the bounded capture or could not be read")
	}
	return body, response.StatusCode, nil
}
func (h *liveHarness) capture(t *testing.T, name string, body []byte) {
	t.Helper()
	if h.captureDir == "" {
		return
	}
	capturePath, err := filepath.Abs(h.captureDir)
	workingDirectory, workingErr := os.Getwd()
	if err != nil || workingErr != nil {
		t.Error("private capture location could not be checked")
		return
	}
	repositoryRoot := filepath.Clean(filepath.Join(workingDirectory, "..", "..", "..", ".."))
	relative, err := filepath.Rel(repositoryRoot, capturePath)
	if err != nil || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
		t.Error("raw page captures must stay outside the source repository")
		return
	}
	if os.MkdirAll(h.captureDir, 0o700) != nil || os.WriteFile(filepath.Join(h.captureDir, name), body, 0o600) != nil {
		t.Error("bounded local page capture could not be saved")
	}
}
func (h *liveHarness) runtimeApplication(t *testing.T, suffix string, entries []byte, base *paasv1alpha1.BaseEnvSource) *paasv1alpha1.Application {
	t.Helper()
	if h.runtimeImage == "" {
		t.Fatal("PHASE1_RUNTIME_IMAGE must identify the imported synthetic fixture image")
	}
	app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Name: "phase1-auto-" + suffix + "-" + h.runID, Namespace: liveNamespace}, Spec: paasv1alpha1.ApplicationSpec{Image: h.runtimeImage, Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}, BaseEnv: base}}
	if len(entries) > 0 {
		if err := json.Unmarshal(entries, &app.Spec.Env); err != nil {
			t.Fatal("synthetic env fixture could not be decoded")
		}
	}
	return h.createApplication(t, app)
}

type runtimeValue struct {
	Present bool   `json:"present"`
	Value   string `json:"value"`
}

func (h *liveHarness) runtimeValues(t *testing.T, domainURL string) map[string]runtimeValue {
	t.Helper()
	var response struct {
		Application string                  `json:"application"`
		Values      map[string]runtimeValue `json:"values"`
	}
	lastStatus, attempts := 0, 0
	category := "request unavailable"
	converged := false
	defer func() {
		if !converged {
			t.Logf("runtime HTTP convergence: last status=%d, category=%s", lastStatus, category)
		} else if attempts > 1 {
			t.Logf("runtime HTTP converged independently of API readiness after %d requests", attempts)
		}
	}()
	h.poll(t, "HTTP 200 and the complete runtime fixture response", 45*time.Second, func() bool {
		attempts++
		body, status, err := h.fetch(t, domainURL)
		lastStatus = status
		category = "request unavailable"
		if err != nil {
			return false
		}
		category = "HTTP status mismatch"
		if status != http.StatusOK {
			return false
		}
		category = "runtime response mismatch"
		response.Application = ""
		response.Values = nil
		if json.Unmarshal(body, &response) != nil || response.Application != "phase1-runtime" || len(response.Values) != 11 {
			return false
		}
		for _, key := range []string{"PHASE1_PUBLIC", "PHASE1_SECRET", "PHASE1_BASE", "PHASE1_EMPTY", "PHASE1_NULL", "PHASE1_BIG", "PHASE1_ARRAY", "PHASE1_OBJECT", "PHASE1_FLAG", "PHASE1_DUP", "PHASE1_CHECK"} {
			if _, present := response.Values[key]; !present {
				return false
			}
		}
		converged = true
		return true
	})
	return response.Values
}
func (h *liveHarness) environmentScenario(t *testing.T) {
	base := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "phase1-auto-base-" + h.runID, Namespace: liveNamespace}, Data: map[string]string{"PHASE1_BASE": "old"}}
	if err := h.kube.Create(h.ctx, base); err != nil {
		t.Fatal("synthetic base creation failed; existing source left unchanged")
	}
	uid := base.UID
	t.Cleanup(func() {
		var current corev1.ConfigMap
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), &current) == nil && current.UID == uid {
			_ = h.kube.Delete(h.ctx, &current, client.Preconditions{UID: &uid})
		}
	})
	if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), base); err != nil {
		t.Fatal("synthetic base snapshot could not be read")
	}
	beforeBase := base.DeepCopy()
	entries := []byte(`[{"name":"PHASE1_PUBLIC","value":"v1"},{"name":"PHASE1_SECRET","value":"synthetic-secret-fixture","secret":true},{"name":"PHASE1_EMPTY","value":""},{"name":"PHASE1_NULL","value":null},{"name":"PHASE1_BIG","value":9007199254740993},{"name":"PHASE1_CHECK","value":"9223372036854775809","secret":1},{"name":"PHASE1_ARRAY","value":[1,2]},{"name":"PHASE1_OBJECT","value":{"mode":"fast"}},{"name":"PHASE1_FLAG","value":false},{"name":"PHASE1_DUP","value":"public-first","overwrite":true},{"name":"PHASE1_DUP","value":"secret-last","secret":"true","overwrite":false},{"name":"PHASE1_DUP","value":"public-last","overwrite":true},{"name":"PHASE1_BASE","value":"new-base-fixture","secret":true,"overwrite":false},{"name":"PHASE1_PUBLIC","secret":true}]`)
	source := &paasv1alpha1.BaseEnvSource{Kind: "ConfigMap", Name: base.Name}
	appA := h.runtimeApplication(t, "env-a", entries, source)
	appB := h.runtimeApplication(t, "env-b", nil, source)
	configure := func(app *paasv1alpha1.Application, domain string) {
		h.update(t, app, func(current *paasv1alpha1.Application) {
			port := int32(8080)
			current.Spec.Port = &port
			current.Spec.Domain = &domain
		})
	}
	domainA, domainB := appA.Name+".local", appB.Name+".local"
	configure(appA, domainA)
	configure(appB, domainB)
	executionA := h.ready(t, appA, 2*time.Minute)
	executionB := h.ready(t, appB, 2*time.Minute)
	values := h.runtimeValues(t, "http://"+domainA+"/")
	expected := map[string]string{"PHASE1_PUBLIC": "v1", "PHASE1_SECRET": "synthetic-secret-fixture", "PHASE1_BASE": "old", "PHASE1_EMPTY": "", "PHASE1_NULL": "null", "PHASE1_BIG": "9007199254740993", "PHASE1_CHECK": "9223372036854775809", "PHASE1_ARRAY": "[1,2]", "PHASE1_OBJECT": `{"mode":"fast"}`, "PHASE1_FLAG": "false", "PHASE1_DUP": "secret-last"}
	for name, value := range expected {
		if got := values[name]; !got.Present || got.Value != value {
			t.Errorf("synthetic process conversion/selection differs for %s", name)
		}
	}
	template, _ := json.Marshal(executionA.deployment.Spec.Template)
	if bytes.Contains(template, []byte("synthetic-secret-fixture")) || bytes.Contains(template, []byte("secret-last")) {
		t.Error("confidential fixture value appeared in literal Pod-template text")
	}
	otherBefore := h.runtimeValues(t, "http://"+domainB+"/")
	if otherBefore["PHASE1_BASE"].Value != "old" {
		t.Error("second consumer did not consume the shared base")
	}
	h.update(t, appA, func(current *paasv1alpha1.Application) {
		for i := range current.Spec.Env {
			var name string
			_ = json.Unmarshal(current.Spec.Env[i].Name, &name)
			if name == "PHASE1_PUBLIC" && len(current.Spec.Env[i].Value) > 0 {
				current.Spec.Env[i].Value = json.RawMessage(`"v2"`)
			}
			if name == "PHASE1_BASE" {
				current.Spec.Env[i].Overwrite = true
			}
		}
	})
	h.ready(t, appA, 2*time.Minute)
	after := h.runtimeValues(t, "http://"+domainA+"/")
	if after["PHASE1_PUBLIC"].Value != "v2" || after["PHASE1_BASE"].Value != "new-base-fixture" {
		t.Error("managed data update or isolated overwrite did not reach a fresh process")
	}
	var currentBase corev1.ConfigMap
	if h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), &currentBase) != nil || !reflect.DeepEqual(beforeBase, &currentBase) {
		t.Error("Operator changed shared base data, metadata or ownership")
	}
	otherAfter := h.runtimeValues(t, "http://"+domainB+"/")
	if !reflect.DeepEqual(otherBefore, otherAfter) {
		t.Error("overwrite changed the second consumer's process environment")
	}
	currentB := h.ready(t, appB, 2*time.Minute)
	if !apiequality.Semantic.DeepEqual(executionB.deployment.Spec.Template, currentB.deployment.Spec.Template) {
		t.Error("overwrite changed another consumer's execution template")
	}
	t.Log("synthetic env conversion, Secret selection, dedicated updates and two-consumer base overwrite passed")
}
