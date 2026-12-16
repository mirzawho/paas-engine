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

// TestPreserveExactStringsThroughFinalApplicationAPI describes: Preserve exact strings through final Application API
//
// Owner-approved 2026-12-16 contract: exact values use JSON strings. Assert decoded
// contents through the final CRD, production TLS admission, Create/Get, Update/Get,
// typed client, Select and generated resources, including nested mixed JSON.
// Escaping and object key order are not contractual. Ordinary numeric, boolean,
// null and empty-string controls remain; arbitrary-precision JSON numbers have no
// API guarantee. Update changes exact strings in both resource destinations.
// No container/workload/HTTP/GC/live-cluster claim.
func TestControlledMissingRequiredSuiteThroughFinalApplicationAPI(t *testing.T) {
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
	var assertEnv func([]byte)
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
		if assertEnv != nil {
			assertEnv(raw)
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
	const createEnv = `[
		{"name":"INT64","value":9007199254740993},
		{"name":"INTEGER","value":42,"secret":1e0},
		{"name":"DECIMAL_NUMBER","value":3.125},
		{"name":"BOOLEAN_TRUE","value":true,"secret":false},
		{"name":"BOOLEAN_FALSE","value":false,"secret":"true"},
		{"name":"NULL","value":null},
		{"name":"EMPTY","value":"","secret":true},
		{"name":"LARGE_STRING","value":"9223372036854775809","secret":"1"},
		{"name":"DECIMAL_STRING","value":"1.0000000000000000000000000000000001","secret":true},
		{"name":"EXPONENT_STRING","value":"1.2300e+2","secret":1},
		{"name":"TRAILING_STRING","value":"123.4500","secret":"1.0"},
		{"name":"ESCAPED_CM","value":"\u03bb \"quoted\" \\ path\nline","secret":"1e0"},
		{"name":"ESCAPED_SECRET","value":"\u03bb \"quoted\" \\ path\nline","secret":"true"},
		{"name":"ARRAY","value":["9223372036854775809",{"large":"9223372036854775809","decimal":"1.0000000000000000000000000000000001","forms":["1.2300e+2","123.4500"],"escaped":"\u03bb \"quoted\" \\ path\nline"},42,true,null,""],"secret":true},
		{"name":"OBJECT","value":{"1.2300e+2":{"strings":["9223372036854775809","1.0000000000000000000000000000000001","1.2300e+2","123.4500"],"escaped":"\u03bb \"quoted\" \\ path\nline"},"controls":[3.125,false,null,""]},"secret":"10e-1"}
	]`
	const updateEnv = `[
		{"name":"INT64","value":9007199254740993},
		{"name":"INTEGER","value":42,"secret":1e0},
		{"name":"DECIMAL_NUMBER","value":3.125},
		{"name":"BOOLEAN_TRUE","value":true,"secret":false},
		{"name":"BOOLEAN_FALSE","value":false,"secret":"true"},
		{"name":"NULL","value":null},
		{"name":"EMPTY","value":"","secret":true},
		{"name":"LARGE_STRING","value":"9223372036854775811","secret":"1"},
		{"name":"DECIMAL_STRING","value":"1.0000000000000000000000000000000002","secret":true},
		{"name":"EXPONENT_STRING","value":"2.3400e+2","secret":1},
		{"name":"TRAILING_STRING","value":"123.4600","secret":"1.0"},
		{"name":"ESCAPED_CM","value":"λ \u0022quoted\u0022 \u005c path\u000aline","secret":"1e0"},
		{"name":"ESCAPED_SECRET","value":"λ \u0022quoted\u0022 \u005c path\u000aline","secret":"true"},
		{"name":"ARRAY","value":["9223372036854775811",{"escaped":"λ \u0022quoted\u0022 \u005c path\u000aline","forms":["2.3400e+2","123.4600"],"decimal":"1.0000000000000000000000000000000002","large":"9223372036854775811"},42,true,null,""],"secret":true},
		{"name":"OBJECT","value":{"controls":[3.125,false,null,""],"1.2300e+2":{"escaped":"λ \u0022quoted\u0022 \u005c path\u000aline","strings":["9223372036854775811","1.0000000000000000000000000000000002","2.3400e+2","123.4600"]}},"secret":"10e-1"}
	]`
	spec := func(image, env string) json.RawMessage {
		return encode(map[string]any{
			"image":     image,
			"resources": map[string]string{"cpu": "100m", "memory": "64Mi"},
			"env":       json.RawMessage(env),
		})
	}
	// Expectations are independently specified, never reconstructed from API output.
	type expectation struct {
		name, created, updated, flag string
		secret                       bool
	}
	expected := []expectation{
		{"INT64", `9007199254740993`, `9007199254740993`, "", false},
		{"INTEGER", `42`, `42`, `1`, true},
		{"DECIMAL_NUMBER", `3.125`, `3.125`, "", false},
		{"BOOLEAN_TRUE", `true`, `true`, `false`, false},
		{"BOOLEAN_FALSE", `false`, `false`, `"true"`, true},
		{"NULL", `null`, `null`, "", false},
		{"EMPTY", `""`, `""`, `true`, true},
		{"LARGE_STRING", `"9223372036854775809"`, `"9223372036854775811"`, `"1"`, false},
		{"DECIMAL_STRING", `"1.0000000000000000000000000000000001"`, `"1.0000000000000000000000000000000002"`, `true`, true},
		{"EXPONENT_STRING", `"1.2300e+2"`, `"2.3400e+2"`, `1`, true},
		{"TRAILING_STRING", `"123.4500"`, `"123.4600"`, `"1.0"`, false},
		{"ESCAPED_CM", `"λ \"quoted\" \\ path\nline"`, `"λ \"quoted\" \\ path\nline"`, `"1e0"`, false},
		{"ESCAPED_SECRET", `"λ \"quoted\" \\ path\nline"`, `"λ \"quoted\" \\ path\nline"`, `"true"`, true},
		{"ARRAY",
			`["9223372036854775809",{"forms":["1.2300e+2","123.4500"],"decimal":"1.0000000000000000000000000000000001","large":"9223372036854775809","escaped":"λ \"quoted\" \\ path\nline"},42,true,null,""]`,
			`["9223372036854775811",{"forms":["2.3400e+2","123.4600"],"decimal":"1.0000000000000000000000000000000002","large":"9223372036854775811","escaped":"λ \"quoted\" \\ path\nline"},42,true,null,""]`,
			`true`, true},
		{"OBJECT",
			`{"controls":[3.125,false,null,""],"1.2300e+2":{"escaped":"λ \"quoted\" \\ path\nline","strings":["9223372036854775809","1.0000000000000000000000000000000001","1.2300e+2","123.4500"]}}`,
			`{"controls":[3.125,false,null,""],"1.2300e+2":{"escaped":"λ \"quoted\" \\ path\nline","strings":["9223372036854775811","1.0000000000000000000000000000000002","2.3400e+2","123.4600"]}}`,
			`"10e-1"`, false},
	}
	expectedValue := func(want expectation, updated bool) string {
		if updated {
			return want.updated
		}
		return want.created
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
				t.Errorf("%s: decoded value changed: got %#v, want %#v", path, got, want)
			}
		}
	}
	checkValues := func(t *testing.T, raw []byte, updated, subtests bool) {
		t.Helper()
		var object struct {
			Spec struct {
				Env []struct {
					Name   string          `json:"name"`
					Value  json.RawMessage `json:"value"`
					Secret json.RawMessage `json:"secret"`
				} `json:"env"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal("exact-string Application value decoding failed")
		}
		if len(object.Spec.Env) != len(expected) {
			t.Errorf("env length %d, want %d", len(object.Spec.Env), len(expected))
		}
		for i, want := range expected {
			checkEntry := func(t *testing.T) {
				t.Helper()
				if i >= len(object.Spec.Env) {
					t.Error("expected env entry is missing")
					return
				}
				got := object.Spec.Env[i]
				if got.Name != want.name {
					t.Errorf("env name/order: got %q, want %q", got.Name, want.name)
				}
				compare(t, want.name+".value", decodeValue(t, []byte(expectedValue(want, updated))), decodeValue(t, got.Value))
				if want.flag == "" {
					if len(got.Secret) != 0 {
						t.Errorf("%s: absent secret flag became %s", want.name, got.Secret)
					}
				} else {
					compare(t, want.name+".secret", decodeValue(t, []byte(want.flag)), decodeValue(t, got.Secret))
				}
			}
			if subtests {
				t.Run(want.name, checkEntry)
			} else {
				checkEntry(t)
			}
		}
	}
	updating := false
	assertEnv = func(raw []byte) { checkValues(t, raw, updating, false) }
	check := func(t *testing.T, raw []byte, image string, generation int64, updated bool) string {
		t.Helper()
		var stored struct {
			Metadata struct {
				Generation      int64  `json:"generation"`
				ResourceVersion string `json:"resourceVersion"`
			} `json:"metadata"`
			Spec struct {
				Image     string            `json:"image"`
				Resources map[string]string `json:"resources"`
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
		checkValues(t, raw, updated, true)
		return stored.Metadata.ResourceVersion
	}
	kube, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("precision typed API client setup failed")
	}
	type generatedSnapshot struct{ name, uid, version, value string }
	beforeGenerated := make(map[string]generatedSnapshot)
	tracePipeline := func(phase string, updated bool) {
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
		if len(selected) != len(expected) {
			t.Errorf("env.Select returned %d entries, want %d", len(selected), len(expected))
		}
		expectByName := make(map[string]expectation)
		for _, want := range expected {
			expectByName[want.name] = want
		}
		checkText := func(stage, name, text string) {
			t.Helper()
			want := expectByName[name]
			wantDecoded := decodeValue(t, []byte(expectedValue(want, updated)))
			if expectedText, ok := wantDecoded.(string); ok {
				if text != expectedText {
					t.Errorf("%s %s: decoded text=%q, want %q", stage, name, text, expectedText)
				}
			} else {
				compare(t, stage+"."+name, wantDecoded, decodeValue(t, []byte(text)))
				var compact bytes.Buffer
				if err := json.Compact(&compact, []byte(text)); err != nil || compact.String() != text {
					t.Errorf("%s %s: non-string value is not compact JSON", stage, name)
				}
			}
		}
		byName := make(map[string]environmentvalues.Result)
		for _, value := range selected {
			want, found := expectByName[value.Name]
			if !found {
				t.Errorf("env.Select returned unexpected name %q", value.Name)
				continue
			}
			if _, duplicate := byName[value.Name]; duplicate {
				t.Errorf("env.Select returned duplicate name %q", value.Name)
			}
			if value.Secret != want.secret || value.Overwrite {
				t.Errorf("env.Select %s: secret=%t overwrite=%t, want secret=%t overwrite=false", value.Name, value.Secret, value.Overwrite, want.secret)
			}
			checkText("env.Select", value.Name, value.Value)
			t.Logf("TRACE %s/env.Select %s=%q secret=%t", phase, value.Name, value.Value, value.Secret)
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
		seenReferences := make(map[string]bool)
		for _, reference := range references {
			want, found := byName[reference.Name]
			if !found || reference.Value != "" || reference.ValueFrom == nil {
				t.Error("trace generated Pod template lacks a dedicated key reference")
				continue
			}
			if seenReferences[reference.Name] {
				t.Errorf("generated Pod template duplicated env reference %q", reference.Name)
			}
			seenReferences[reference.Name] = true
			var got, kind string
			var generated client.Object
			switch {
			case !want.Secret && reference.ValueFrom.ConfigMapKeyRef != nil && reference.ValueFrom.SecretKeyRef == nil:
				ref := reference.ValueFrom.ConfigMapKeyRef
				var source corev1.ConfigMap
				if err := kube.Get(ctx, client.ObjectKey{Namespace: "default", Name: ref.Name}, &source); err != nil {
					t.Fatal("precision generated ConfigMap Get failed")
				}
				checkOwner(&source)
				generated = &source
				value, exists := source.Data[ref.Key]
				if !exists {
					t.Errorf("generated ConfigMap lacks key %q", ref.Key)
				}
				got, kind = value, "ConfigMap"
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
				generated = &source
				value, exists := source.Data[ref.Key]
				if !exists {
					t.Errorf("generated Secret lacks key %q", ref.Key)
				}
				got, kind = string(value), "Secret"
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
			// Check the owner contract directly, not just adjacent-stage integrity.
			checkText("generated-"+kind, reference.Name, got)
			if !updated {
				beforeGenerated[reference.Name] = generatedSnapshot{generated.GetName(), string(generated.GetUID()), generated.GetResourceVersion(), got}
			} else {
				before, found := beforeGenerated[reference.Name]
				// Generation-scoped replacement and an in-place version advance
				// both prove a fresh source; do not mandate either mechanism.
				if !found || (generated.GetName() == before.name && string(generated.GetUID()) == before.uid && generated.GetResourceVersion() == before.version) {
					t.Errorf("generated %s %s did not advance for the updated Spec", kind, reference.Name)
				}
				entry := expectByName[reference.Name]
				if entry.created != entry.updated && got == before.value {
					t.Errorf("generated %s %s retained the old exact-string value", kind, reference.Name)
				}
			}
			t.Logf("TRACE %s/generated-%s %s=%q; Pod-template key reference, controller owner and resource update checked", phase, kind, reference.Name, got)
		}
	}
	const collection = "/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/default/applications"
	const name = "precision-roundtrip"
	application := encode(map[string]any{
		"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application",
		"metadata": map[string]string{"name": name, "namespace": "default"},
		"spec":     spec("nginx:latest", createEnv),
	})
	createdResponse := request(http.MethodPost, collection, application, http.StatusCreated)
	observeAdmission(admissionv1.Create)
	observe("POST/raw-response", createdResponse)
	createStorageObserved := observeStorage("Create")
	created := request(http.MethodGet, collection+"/"+name, nil, http.StatusOK)
	observe("Create/raw-Get", created)
	var createVersion string
	t.Run("CreateGet", func(t *testing.T) {
		createVersion = check(t, created, "nginx:latest", 1, false)
	})
	tracePipeline("Create", false)
	// Supply independently defined new string contents, not retrieved expectations.
	// Reconcile writes Status, so refresh resourceVersion from a real Get.
	beforeUpdate := request(http.MethodGet, collection+"/"+name, nil, http.StatusOK)
	var update map[string]json.RawMessage
	if err := json.Unmarshal(beforeUpdate, &update); err != nil {
		t.Fatal("precision Update JSON construction failed")
	}
	update["spec"] = spec("nginx:stable", updateEnv)
	updating = true
	updatedResponse := request(http.MethodPut, collection+"/"+name, encode(update), http.StatusOK)
	observeAdmission(admissionv1.Update)
	observe("PUT/raw-response", updatedResponse)
	updateStorageObserved := observeStorage("Update")
	updated := request(http.MethodGet, collection+"/"+name, nil, http.StatusOK)
	observe("Update/raw-Get", updated)
	t.Run("UpdateGet", func(t *testing.T) {
		updateVersion := check(t, updated, "nginx:stable", 2, true)
		if updateVersion == createVersion {
			t.Error("valid Spec update did not change resourceVersion")
		}
	})
	tracePipeline("Update", true)
	if createStorageObserved && updateStorageObserved {
		t.Log("TRACE storage bound: exact synthetic Application key read directly through the existing Etcd HTTP gateway after Create and Update; no other storage keys read")
	} else {
		t.Log("TRACE storage bound: direct persisted Etcd observation incomplete; do not infer unobserved storage bytes")
	}
}
