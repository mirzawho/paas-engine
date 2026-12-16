//go:build integration

package admission

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	applicationcontroller "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	environmentvalues "github.com/mirzawho/paas-engine/modules/operator/internal/env"
	admissionv1 "k8s.io/api/admission/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	ctrladmission "sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// TestPreserveLosslessNumbersThroughFinalApplicationAPI describes: Preserve lossless numbers through final Application API
//
// Issue #5 AC-3 and original lossless-number contract: send raw JSON requests through the delivered final Application CRD and production TLS validating admission in an isolated real API. Valid raw numeric env values 9007199254740993, 9223372036854775809 and 1.0000000000000000000000000000000001 must retain their exact mathematical values after Create/Get and a valid Update/Get (also exercise nested array/object values). Keep client encoding/decoding raw (json.RawMessage or json.Number), never float64, and compare independently specified expected numeric values without deriving expectations from retrieved data. Strings are a control, not substitutes for numeric inputs. Use Get responses for resourceVersion and verify actual accepted Spec/generation. If the current final API normalizes numbers, real assertions must fail and return precise behavioral RED evidence; do not merely log limitations, skip, substitute strings or weaken expectations. This missing criterion is known blocked; do not modify production, public API or architecture to make it pass. No container/workload/HTTP/GC/cluster claim. Preserve all existing tests.
func TestPreserveLosslessNumbersThroughFinalApplicationAPI(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	environment := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{filepath.Join("..", "..", "config", "webhook")}},
	}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal("isolated precision API server/manifest setup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated precision API server shutdown failed")
		} else {
			t.Log("isolated precision API server stopped")
		}
	})
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := paasv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := networkingv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	serving := environment.WebhookInstallOptions
	server := webhook.NewServer(webhook.Options{Host: serving.LocalServingHost, Port: serving.LocalServingPort, CertDir: serving.LocalServingCertDir})
	manager, err := ctrl.NewManager(cfg, ctrl.Options{Scheme: scheme, Metrics: metricsserver.Options{BindAddress: "0"}, HealthProbeBindAddress: "0", WebhookServer: server})
	if err != nil {
		t.Fatal("isolated precision admission Manager setup failed")
	}
	var captureMu sync.Mutex
	captured := make(map[admissionv1.Operation][]byte)
	productionHandler := &Handler{}
	manager.GetWebhookServer().Register("/validate-application", &ctrladmission.Webhook{
		Handler: ctrladmission.HandlerFunc(func(ctx context.Context, request ctrladmission.Request) ctrladmission.Response {
			if request.Name == "precision-roundtrip" && request.Namespace == "default" && request.SubResource == "" &&
				(request.Operation == admissionv1.Create || request.Operation == admissionv1.Update) {
				captureMu.Lock()
				captured[request.Operation] = bytes.Clone(request.Object.Raw)
				captureMu.Unlock()
			}
			return productionHandler.Handle(ctx, request)
		}),
	})
	ctx, cancel := context.WithCancel(context.Background())
	managerDone := make(chan error, 1)
	go func() { managerDone <- manager.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-managerDone:
			if err != nil {
				t.Error("precision admission Manager shutdown failed")
			} else {
				t.Log("precision admission Manager stopped")
			}
		case <-time.After(10 * time.Second):
			t.Error("precision admission Manager did not stop")
		}
	})
	ready := server.StartedChecker()
	deadline := time.Now().Add(10 * time.Second)
	for ready(nil) != nil {
		select {
		case <-managerDone:
			t.Fatal("precision admission Manager exited before serving")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("precision TLS admission endpoint did not become ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		t.Fatal("isolated precision raw HTTP client setup failed")
	}
	httpClient.Timeout = 10 * time.Second
	// Emit only synthetic env values, never API endpoints, credentials or metadata.
	observe := func(stage string, raw []byte) {
		t.Helper()
		var object struct {
			Spec struct {
				Env []struct {
					Name  string          `json:"name"`
					Value json.RawMessage `json:"value"`
				} `json:"env"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(raw, &object); err != nil || len(object.Spec.Env) == 0 {
			t.Fatalf("trace %s: synthetic Application env unavailable", stage)
		}
		for _, entry := range object.Spec.Env {
			t.Logf("TRACE %s %s=%s", stage, entry.Name, entry.Value)
		}
	}
	observeAdmission := func(operation admissionv1.Operation) {
		t.Helper()
		captureMu.Lock()
		raw := bytes.Clone(captured[operation])
		captureMu.Unlock()
		observe(string(operation)+"/admission-before-production-Handler", raw)
	}
	request := func(method, path string, body []byte, wantStatus int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.Host, "/")+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal("precision raw request construction failed")
		}
		req.Header.Set("Content-Type", "application/json")
		if method == http.MethodPost || method == http.MethodPut {
			observe(method+"/outbound-serialized-body", body)
		}
		response, err := httpClient.Do(req)
		if err != nil {
			t.Fatal("precision raw API request failed")
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal("precision raw response read failed")
		}
		if response.StatusCode != wantStatus {
			t.Fatalf("%s precision Application: HTTP %d, want %d", method, response.StatusCode, wantStatus)
		}
		return raw
	}
	encode := func(value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal("precision fixture encoding failed")
		}
		return raw
	}
	observeStorage := func(phase string) bool {
		t.Helper()
		if environment.ControlPlane.Etcd == nil || environment.ControlPlane.Etcd.URL == nil {
			t.Logf("TRACE %s/direct-storage unavailable: isolated envtest Etcd URL absent", phase)
			return false
		}
		// Pinned Kubernetes v1.37.0:
		// pkg/kubeapiserver/options/options.go: DefaultEtcdPathPrefix = "/registry".
		// apiserver/pkg/server/options/etcd.go: SimpleStorageFactory.ResourcePrefix
		// returns group/resource; generic/registry.NamespaceKeyFunc adds namespace/name.
		// apiextensions-apiserver/pkg/cmd/server/options.NewCRDRESTOptionsGetter uses
		// that SimpleStorageFactory. Do not probe other keys or request a range_end.
		prefix := environment.ControlPlane.APIServer.Configure().Get("etcd-prefix").Get([]string{"/registry"})
		if len(prefix) != 1 || prefix[0] != "/registry" {
			t.Logf("TRACE %s/direct-storage unavailable: fixture storage prefix differs from sourced default", phase)
			return false
		}
		const storageKey = "/registry/paas.mhmirzaei.ir/applications/default/precision-roundtrip"
		endpoint := *environment.ControlPlane.Etcd.URL
		endpoint.Path, endpoint.RawQuery, endpoint.Fragment = "/v3/kv/range", "", ""
		body := encode(map[string]string{"key": base64.StdEncoding.EncodeToString([]byte(storageKey)), "limit": "1"})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
		if err != nil {
			t.Fatal("precision exact-key storage request construction failed")
		}
		req.Header.Set("Content-Type", "application/json")
		transport := &http.Transport{Proxy: nil}
		defer transport.CloseIdleConnections()
		gateway := &http.Client{
			Timeout: 3 * time.Second, Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		response, err := gateway.Do(req)
		if err != nil {
			t.Logf("TRACE %s/direct-storage unavailable: existing Etcd HTTP gateway request failed; no configuration changed", phase)
			return false
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Logf("TRACE %s/direct-storage unavailable: existing Etcd HTTP gateway returned HTTP %d", phase, response.StatusCode)
			return false
		}
		var result struct {
			KVs []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"kvs"`
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil || len(result.KVs) != 1 {
			t.Logf("TRACE %s/direct-storage unavailable: exact-key response did not contain one value", phase)
			return false
		}
		key, keyErr := base64.StdEncoding.DecodeString(result.KVs[0].Key)
		raw, valueErr := base64.StdEncoding.DecodeString(result.KVs[0].Value)
		if keyErr != nil || valueErr != nil || string(key) != storageKey || !json.Valid(raw) {
			t.Logf("TRACE %s/direct-storage unavailable: exact-key value was not confirmed JSON storage", phase)
			return false
		}
		var identity struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Metadata   struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &identity); err != nil || identity.APIVersion != paasv1alpha1.GroupVersion.String() ||
			identity.Kind != "Application" || identity.Metadata.Name != "precision-roundtrip" || identity.Metadata.Namespace != "default" {
			t.Logf("TRACE %s/direct-storage unavailable: exact-key synthetic Application identity not confirmed", phase)
			return false
		}
		observe(phase+"/direct-etcd-stored-JSON", raw)
		return true
	}
	const inputEnv = `[
		{"name":"INT64","value":9007199254740993},
		{"name":"BEYOND_INT64","value":9223372036854775809},
		{"name":"DECIMAL","value":1.0000000000000000000000000000000001,"secret":true},
		{"name":"ARRAY","value":[9007199254740993,{"large":9223372036854775809,"decimal":1.0000000000000000000000000000000001}],"secret":true},
		{"name":"OBJECT","value":{"numbers":[9007199254740993,9223372036854775809,1.0000000000000000000000000000000001]}},
		{"name":"STRING_CONTROLS","value":["9007199254740993","9223372036854775809","1.0000000000000000000000000000000001"]}
	]`
	spec := func(image string) json.RawMessage {
		return encode(map[string]any{
			"image":     image,
			"resources": map[string]string{"cpu": "100m", "memory": "64Mi"},
			"env":       json.RawMessage(inputEnv),
		})
	}
	// Expectations are independently specified, never reconstructed from API output.
	expected := []struct{ name, value string }{
		{"INT64", `9007199254740993`},
		{"BEYOND_INT64", `9223372036854775809`},
		{"DECIMAL", `1.0000000000000000000000000000000001`},
		{"ARRAY", `[9007199254740993,{"large":9223372036854775809,"decimal":1.0000000000000000000000000000000001}]`},
		{"OBJECT", `{"numbers":[9007199254740993,9223372036854775809,1.0000000000000000000000000000000001]}`},
		{"STRING_CONTROLS", `["9007199254740993","9223372036854775809","1.0000000000000000000000000000000001"]`},
	}
	decodeValue := func(t *testing.T, raw []byte) any {
		t.Helper()
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			t.Fatal("precision value JSON decoding failed")
		}
		return value
	}
	var compare func(*testing.T, string, any, any)
	compare = func(t *testing.T, path string, want, got any) {
		t.Helper()
		switch want := want.(type) {
		case json.Number:
			gotNumber, ok := got.(json.Number)
			if !ok {
				t.Errorf("%s: numeric input became %T", path, got)
				return
			}
			wantRat, wantOK := new(big.Rat).SetString(string(want))
			gotRat, gotOK := new(big.Rat).SetString(string(gotNumber))
			if !wantOK || !gotOK {
				t.Fatal("precision rational comparison setup failed")
			}
			if wantRat.Cmp(gotRat) != 0 {
				t.Errorf("%s: got number %s, want exact mathematical value %s", path, gotNumber, want)
			}
		case []any:
			gotArray, ok := got.([]any)
			if !ok || len(gotArray) != len(want) {
				t.Errorf("%s: array shape changed", path)
				return
			}
			for i := range want {
				compare(t, path+"["+string(encode(i))+"]", want[i], gotArray[i])
			}
		case map[string]any:
			gotObject, ok := got.(map[string]any)
			if !ok || len(gotObject) != len(want) {
				t.Errorf("%s: object shape changed", path)
				return
			}
			for key, value := range want {
				compare(t, path+"."+key, value, gotObject[key])
			}
		default:
			if !reflect.DeepEqual(want, got) {
				t.Errorf("%s: string control changed: got %v, want %v", path, got, want)
			}
		}
	}
	check := func(t *testing.T, raw []byte, image string, generation int64) string {
		t.Helper()
		var stored struct {
			Metadata struct {
				Generation      int64  `json:"generation"`
				ResourceVersion string `json:"resourceVersion"`
			} `json:"metadata"`
			Spec struct {
				Image     string            `json:"image"`
				Resources map[string]string `json:"resources"`
				Env       []struct {
					Name  string          `json:"name"`
					Value json.RawMessage `json:"value"`
				} `json:"env"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(raw, &stored); err != nil {
			t.Fatal("precision Application JSON decoding failed")
		}
		if stored.Metadata.Generation != generation || stored.Metadata.ResourceVersion == "" {
			t.Errorf("stored metadata: generation %d, want %d and a resourceVersion", stored.Metadata.Generation, generation)
		}
		if stored.Spec.Image != image || stored.Spec.Resources["cpu"] != "100m" || stored.Spec.Resources["memory"] != "64Mi" {
			t.Error("accepted image/resources Spec was not preserved")
		}
		if len(stored.Spec.Env) != len(expected) {
			t.Errorf("stored env length %d, want %d", len(stored.Spec.Env), len(expected))
		}
		for i, want := range expected {
			t.Run(want.name, func(t *testing.T) {
				if i >= len(stored.Spec.Env) {
					t.Error("expected env entry is missing")
					return
				}
				got := stored.Spec.Env[i]
				if got.Name != want.name {
					t.Errorf("env name/order: got %q, want %q", got.Name, want.name)
				}
				compare(t, "value", decodeValue(t, []byte(want.value)), decodeValue(t, got.Value))
			})
		}
		return stored.Metadata.ResourceVersion
	}
	kube, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("precision typed API client setup failed")
	}
	tracePipeline := func(phase string) {
		t.Helper()
		var application paasv1alpha1.Application
		key := client.ObjectKey{Namespace: "default", Name: "precision-roundtrip"}
		if err := kube.Get(ctx, key, &application); err != nil {
			t.Fatal("precision typed Application Get failed")
		}
		observe(phase+"/typed-client-Get", encode(&application))
		var items []environmentvalues.Item
		for _, entry := range application.Spec.Env {
			var name string
			if err := json.Unmarshal(entry.Name, &name); err != nil {
				t.Fatal("precision typed env name decoding failed")
			}
			items = append(items, environmentvalues.Item{Name: name, Value: entry.Value, Secret: entry.Secret, Overwrite: entry.Overwrite})
		}
		selected, err := environmentvalues.Select(items)
		if err != nil {
			t.Fatal("precision production env.Select failed")
		}
		byName := make(map[string]environmentvalues.Result)
		for i, value := range selected {
			var compact bytes.Buffer
			if err := json.Compact(&compact, items[i].Value); err != nil {
				t.Fatal("precision typed value compaction failed")
			}
			// Downstream integrity is separate from the original exact-number assertions.
			if value.Value != compact.String() {
				t.Errorf("trace %s/%s: env.Select changed the already-observed typed value", phase, value.Name)
			}
			t.Logf("TRACE %s/env.Select %s=%s secret=%t", phase, value.Name, value.Value, value.Secret)
			byName[value.Name] = value
		}
		reconciler := &applicationcontroller.Reconciler{Client: kube, APIReader: kube, Scheme: scheme, IngressClassName: "traefik"}
		if _, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal("precision production Reconcile failed")
		}
		checkOwner := func(object client.Object) {
			t.Helper()
			owner := metav1.GetControllerOf(object)
			if owner == nil || owner.UID != application.UID || owner.Name != application.Name ||
				owner.Kind != "Application" || owner.APIVersion != paasv1alpha1.GroupVersion.String() {
				t.Error("trace generated resource controller owner does not match Application")
			}
		}
		var deployments appsv1.DeploymentList
		if err := kube.List(ctx, &deployments, client.InNamespace("default")); err != nil {
			t.Fatal("precision generated Deployment List failed")
		}
		if len(deployments.Items) != 1 || len(deployments.Items[0].Spec.Template.Spec.Containers) != 1 {
			t.Fatal("precision expected one generated Deployment/container template")
		}
		deployment := &deployments.Items[0]
		checkOwner(deployment)
		references := deployment.Spec.Template.Spec.Containers[0].Env
		if len(references) != len(selected) {
			t.Error("trace generated Pod template env reference count changed")
		}
		for _, reference := range references {
			want, found := byName[reference.Name]
			if !found || reference.Value != "" || reference.ValueFrom == nil {
				t.Error("trace generated Pod template lacks a dedicated key reference")
				continue
			}
			var got, kind string
			switch {
			case !want.Secret && reference.ValueFrom.ConfigMapKeyRef != nil && reference.ValueFrom.SecretKeyRef == nil:
				ref := reference.ValueFrom.ConfigMapKeyRef
				var source corev1.ConfigMap
				if err := kube.Get(ctx, client.ObjectKey{Namespace: "default", Name: ref.Name}, &source); err != nil {
					t.Fatal("precision generated ConfigMap Get failed")
				}
				checkOwner(&source)
				got, kind = source.Data[ref.Key], "ConfigMap"
				if ref.Key != reference.Name {
					t.Error("trace ConfigMap key reference changed")
				}
			case want.Secret && reference.ValueFrom.SecretKeyRef != nil && reference.ValueFrom.ConfigMapKeyRef == nil:
				ref := reference.ValueFrom.SecretKeyRef
				var source corev1.Secret
				if err := kube.Get(ctx, client.ObjectKey{Namespace: "default", Name: ref.Name}, &source); err != nil {
					t.Fatal("precision generated synthetic Secret Get failed")
				}
				checkOwner(&source)
				got, kind = string(source.Data[ref.Key]), "Secret"
				if ref.Key != reference.Name {
					t.Error("trace Secret key reference changed")
				}
			default:
				t.Error("trace generated env destination/reference changed")
				continue
			}
			if got != want.Value {
				t.Errorf("trace %s/%s: generated source differs from env.Select", phase, reference.Name)
			}
			t.Logf("TRACE %s/generated-%s %s=%s; Pod-template key reference and controller owner checked", phase, kind, reference.Name, got)
		}
	}
	const collection = "/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/default/applications"
	const name = "precision-roundtrip"
	application := encode(map[string]any{
		"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application",
		"metadata": map[string]string{"name": name, "namespace": "default"},
		"spec":     spec("nginx:latest"),
	})
	createdResponse := request(http.MethodPost, collection, application, http.StatusCreated)
	observeAdmission(admissionv1.Create)
	observe("POST/raw-response", createdResponse)
	createStorageObserved := observeStorage("Create")
	created := request(http.MethodGet, collection+"/"+name, nil, http.StatusOK)
	observe("Create/raw-Get", created)
	var createVersion string
	t.Run("CreateGet", func(t *testing.T) {
		createVersion = check(t, created, "nginx:latest", 1)
	})
	tracePipeline("Create")
	// Resubmit the original raw numbers, not the possibly normalized stored Spec.
	// Reconcile writes Status, so refresh resourceVersion from a real Get.
	beforeUpdate := request(http.MethodGet, collection+"/"+name, nil, http.StatusOK)
	var update map[string]json.RawMessage
	if err := json.Unmarshal(beforeUpdate, &update); err != nil {
		t.Fatal("precision Update JSON construction failed")
	}
	update["spec"] = spec("nginx:stable")
	updatedResponse := request(http.MethodPut, collection+"/"+name, encode(update), http.StatusOK)
	observeAdmission(admissionv1.Update)
	observe("PUT/raw-response", updatedResponse)
	updateStorageObserved := observeStorage("Update")
	updated := request(http.MethodGet, collection+"/"+name, nil, http.StatusOK)
	observe("Update/raw-Get", updated)
	t.Run("UpdateGet", func(t *testing.T) {
		updateVersion := check(t, updated, "nginx:stable", 2)
		if updateVersion == createVersion {
			t.Error("valid Spec update did not change resourceVersion")
		}
	})
	tracePipeline("Update")
	if createStorageObserved && updateStorageObserved {
		t.Log("TRACE storage bound: exact synthetic Application key read directly through the existing Etcd HTTP gateway after Create and Update; no other storage keys read")
	} else {
		t.Log("TRACE storage bound: direct persisted Etcd observation incomplete; do not infer unobserved storage bytes")
	}
}
