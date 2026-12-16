//go:build integration

package admission

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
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

// TestRejectInvalidAPIRequestsThroughAdmission exercises the generated schema
// and actual TLS admission handler. It does not execute a workload controller.
func TestRejectInvalidAPIRequestsThroughAdmission(t *testing.T) {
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
		t.Fatal("isolated admission API server/manifest setup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated admission API server shutdown failed")
		}
	})
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := paasv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := admissionv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	serving := environment.WebhookInstallOptions
	server := webhook.NewServer(webhook.Options{Host: serving.LocalServingHost, Port: serving.LocalServingPort, CertDir: serving.LocalServingCertDir})
	manager, err := ctrl.NewManager(cfg, ctrl.Options{Scheme: scheme, Metrics: metricsserver.Options{BindAddress: "0"}, HealthProbeBindAddress: "0", WebhookServer: server})
	if err != nil {
		t.Fatal("isolated admission Manager setup failed")
	}
	manager.GetWebhookServer().Register("/validate-application", &ctrladmission.Webhook{Handler: &Handler{}})
	ctx, cancel := context.WithCancel(context.Background())
	managerDone := make(chan error, 1)
	go func() { managerDone <- manager.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-managerDone:
			if err != nil {
				t.Error("admission Manager shutdown failed")
			}
		case <-time.After(10 * time.Second):
			t.Error("admission Manager did not stop")
		}
	})
	ready := server.StartedChecker()
	deadline := time.Now().Add(10 * time.Second)
	for ready(nil) != nil {
		select {
		case <-managerDone:
			t.Fatal("admission Manager exited before serving")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("TLS admission endpoint did not become ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		t.Fatal("isolated admission raw HTTP client setup failed")
	}
	request := func(method, path string, body []byte) ([]byte, int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.Host, "/")+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal("raw admission request construction failed")
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := httpClient.Do(req)
		if err != nil {
			t.Fatal("raw admission API request failed")
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal("raw admission response read failed")
		}
		return raw, response.StatusCode
	}
	encode := func(v any) []byte {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	const collection = "/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/default/applications"
	validSpec := json.RawMessage(`{"image":"nginx:latest","resources":{"cpu":"100m","memory":"64Mi"}}`)
	application := func(name string, spec json.RawMessage) []byte {
		return encode(map[string]any{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "metadata": map[string]string{"name": name, "namespace": "default"}, "spec": spec})
	}
	set := func(field, value string) json.RawMessage {
		var spec map[string]json.RawMessage
		if err := json.Unmarshal(validSpec, &spec); err != nil {
			t.Fatal(err)
		}
		if value == "" {
			delete(spec, field)
		} else {
			spec[field] = json.RawMessage(value)
		}
		return encode(spec)
	}
	baseline, status := request(http.MethodPost, collection, application("stable", validSpec))
	if status != http.StatusCreated {
		t.Fatalf("valid Application Create HTTP %d: %s", status, baseline)
	}
	type stored struct {
		Metadata struct {
			Generation      int64  `json:"generation"`
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Spec json.RawMessage `json:"spec"`
	}
	var stable stored
	if err := json.Unmarshal(baseline, &stable); err != nil {
		t.Fatal(err)
	}
	var minimal map[string]json.RawMessage
	if err := json.Unmarshal(stable.Spec, &minimal); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"port", "domain", "env", "baseEnv"} {
		if _, exists := minimal[field]; exists {
			t.Errorf("unexpected default for optional spec.%s", field)
		}
	}
	invalid := []struct {
		name string
		spec json.RawMessage
	}{
		{"image-syntax", set("image", `"invalid image"`)},
		{"image-missing", set("image", ``)},
		{"CPU-below", set("resources", `{"cpu":"99m","memory":"64Mi"}`)},
		{"memory-below", set("resources", `{"cpu":"100m","memory":"63Mi"}`)},
		{"port-null", set("port", `null`)},
		{"port-fractional", set("port", `1.5`)},
		{"domain-without-port", set("domain", `"app.example.test"`)},
		{"env-null", set("env", `null`)},
		{"env-name", set("env", `[{"name":"A=B","value":"fixture-only"}]`)},
		{"env-name-missing", set("env", `[{"value":null}]`)},
		{"secret-array", set("env", `[{"name":"A","value":1,"secret":[]}]`)},
		{"secret-object", set("env", `[{"name":"A","value":1,"secret":{}}]`)},
		{"secret-array-without-value", set("env", `[{"secret":[]}]`)},
		{"overwrite-null", set("env", `[{"name":"A","value":1,"overwrite":null}]`)},
		{"overwrite-null-without-value", set("env", `[{"overwrite":null}]`)},
		{"base-kind", set("baseEnv", `{"kind":"Other","name":"shared"}`)},
		{"base-name", set("baseEnv", `{"kind":"Secret","name":"InvalidName"}`)},
		{"base-namespace", set("baseEnv", `{"kind":"ConfigMap","name":"shared","namespace":"another"}`)},
		{"base-empty", set("baseEnv", `{}`)},
		{"base-kind-missing", set("baseEnv", `{"name":"shared"}`)},
		{"base-name-missing", set("baseEnv", `{"kind":"Secret"}`)},
		{"base-kind-type", set("baseEnv", `{"kind":1,"name":"shared"}`)},
		{"base-name-type", set("baseEnv", `{"kind":"Secret","name":1}`)},
		{"base-current-namespace", set("baseEnv", `{"kind":"ConfigMap","name":"shared","namespace":"default"}`)},
		{"base-empty-namespace", set("baseEnv", `{"kind":"Secret","name":"shared","namespace":""}`)},
		{"base-null-namespace", set("baseEnv", `{"kind":"Secret","name":"shared","namespace":null}`)},
		{"base-namespace-ref", set("baseEnv", `{"kind":"Secret","name":"shared","namespaceRef":{"name":"another"}}`)},
	}
	// Both local kinds exist: an unsupported namespace signal must be rejected,
	// not dropped and silently reinterpreted as a reference to either local source.
	local, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("local-source trap client setup failed")
	}
	for _, source := range []client.Object{
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "shared", Namespace: "default"}, Data: map[string]string{"BASE": "local"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "shared", Namespace: "default"}, Data: map[string][]byte{"BASE": []byte("synthetic-local")}},
	} {
		if err := local.Create(ctx, source); err != nil {
			t.Fatal("local-source trap setup failed")
		}
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			name := strings.ToLower(tc.name)
			response, status := request(http.MethodPost, collection, application(name, tc.spec))
			if status != http.StatusBadRequest && status != http.StatusForbidden && status != http.StatusUnprocessableEntity {
				t.Errorf("invalid Create HTTP %d; expected validation denial: %s", status, response)
				return
			}
			_, status = request(http.MethodGet, collection+"/"+name, nil)
			if status != http.StatusNotFound {
				t.Errorf("rejected Create persisted an Application; Get HTTP %d", status)
			}
			var update map[string]json.RawMessage
			if err := json.Unmarshal(baseline, &update); err != nil {
				t.Fatal(err)
			}
			update["spec"] = tc.spec
			response, status = request(http.MethodPut, collection+"/stable", encode(update))
			if status != http.StatusBadRequest && status != http.StatusForbidden && status != http.StatusUnprocessableEntity {
				t.Errorf("invalid Update HTTP %d; expected validation denial: %s", status, response)
				return
			}
			after, status := request(http.MethodGet, collection+"/stable", nil)
			if status != http.StatusOK {
				t.Fatalf("valid stored Application Get HTTP %d", status)
			}
			var actual stored
			if err := json.Unmarshal(after, &actual); err != nil {
				t.Fatal(err)
			}
			if stable.Metadata.Generation != actual.Metadata.Generation || !bytes.Equal(stable.Spec, actual.Spec) {
				t.Error("rejected Update changed prior stored Spec or generation")
			}
		})
	}
	t.Run("valid Spec update persists and advances generation", func(t *testing.T) {
		var update map[string]json.RawMessage
		if err := json.Unmarshal(baseline, &update); err != nil {
			t.Fatal(err)
		}
		update["spec"] = set("image", `"nginx:stable"`)
		response, status := request(http.MethodPut, collection+"/stable", encode(update))
		if status != http.StatusOK {
			t.Fatalf("valid Update HTTP %d: %s", status, response)
		}
		after, status := request(http.MethodGet, collection+"/stable", nil)
		if status != http.StatusOK {
			t.Fatalf("valid updated Get HTTP %d", status)
		}
		var actual stored
		if err := json.Unmarshal(after, &actual); err != nil {
			t.Fatal(err)
		}
		var spec map[string]json.RawMessage
		if err := json.Unmarshal(actual.Spec, &spec); err != nil {
			t.Fatal(err)
		}
		if actual.Metadata.Generation != stable.Metadata.Generation+1 || string(spec["image"]) != `"nginx:stable"` {
			t.Error("valid Spec update was not persisted with advanced generation")
		}
	})
	t.Run("heterogeneous raw environment roundtrip", func(t *testing.T) {
		input := json.RawMessage(`[
   {"name":123}, {"name":"NULL","value":null}, {"name":"EMPTY","value":""},
   {"name":"BOOL","value":false}, {"name":"BIG","value":9007199254740993},
   {"name":"EXACT","value":"9223372036854775809"},
   {"name":"EXACT_DECIMAL","value":"1.0000000000000000000000000000000001"},
   {"name":"ARRAY","value":[1,null,""]}, {"name":"OBJECT","value":{"nested":true}},
   {"name":"DUP","value":1,"secret":true}, {"name":"DUP","value":2,"secret":1},
   {"name":"DUP","value":3,"secret":"true"}, {"name":"DUP","value":4,"secret":null,"overwrite":true}
  ]`)
		created, status := request(http.MethodPost, collection, application("env-roundtrip", set("env", string(input))))
		if status != http.StatusCreated {
			t.Fatalf("heterogeneous Create HTTP %d: %s", status, created)
		}
		raw, status := request(http.MethodGet, collection+"/env-roundtrip", nil)
		if status != http.StatusOK {
			t.Fatalf("heterogeneous Get HTTP %d", status)
		}
		var object struct {
			Spec struct {
				Env []map[string]json.RawMessage `json:"env"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		var expected []map[string]json.RawMessage
		if err := json.Unmarshal(input, &expected); err != nil {
			t.Fatal(err)
		}
		if len(object.Spec.Env) != len(expected) {
			t.Fatal("environment length/order not preserved")
		}
		for i, item := range expected {
			actual := object.Spec.Env[i]
			if !bytes.Equal(actual["name"], item["name"]) {
				t.Errorf("name/order changed at env item %d", i)
			}
			for _, field := range []string{"value", "secret"} {
				want, wantPresent := item[field]
				got, gotPresent := actual[field]
				if wantPresent != gotPresent {
					t.Errorf("env item %d %s presence changed", i, field)
					continue
				}
				if !wantPresent {
					continue
				}
				var a, b bytes.Buffer
				if err := json.Compact(&a, want); err != nil {
					t.Fatal(err)
				}
				if err := json.Compact(&b, got); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(a.Bytes(), b.Bytes()) {
					t.Errorf("env item %d %s value changed", i, field)
				}
			}
			overwrite := item["overwrite"]
			if overwrite == nil {
				overwrite = json.RawMessage("false")
			}
			if !bytes.Equal(actual["overwrite"], overwrite) {
				t.Errorf("env item %d overwrite/default changed", i)
			}
		}
	})
	for _, base := range []struct{ name, value string }{
		{"base-null", `null`}, {"base-configmap", `{"kind":"ConfigMap","name":"shared-base"}`}, {"base-secret", `{"kind":"Secret","name":"shared-base"}`},
	} {
		t.Run(base.name, func(t *testing.T) {
			raw, status := request(http.MethodPost, collection, application(base.name, set("baseEnv", base.value)))
			if status != http.StatusCreated {
				t.Fatalf("valid base reference Create HTTP %d: %s", status, raw)
			}
		})
	}
	t.Run("Status subresource independent of Spec", func(t *testing.T) {
		kube, err := client.New(cfg, client.Options{Scheme: scheme})
		if err != nil {
			t.Fatal("status test client setup failed")
		}
		var before paasv1alpha1.Application
		key := client.ObjectKey{Namespace: "default", Name: "stable"}
		if err := kube.Get(ctx, key, &before); err != nil {
			t.Fatalf("typed Application Get failed (%T)", err)
		}
		update := before.DeepCopy()
		update.Status.ObservedGeneration = before.Generation
		update.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "Testing", Message: "synthetic integration status", ObservedGeneration: before.Generation, LastTransitionTime: metav1.Now()}}
		if err := kube.Status().Update(ctx, update); err != nil {
			t.Fatalf("Status subresource update failed (%T)", err)
		}
		var after paasv1alpha1.Application
		if err := kube.Get(ctx, key, &after); err != nil {
			t.Fatalf("typed Application Get failed (%T)", err)
		}
		if before.Generation != after.Generation || !reflect.DeepEqual(before.Spec, after.Spec) {
			t.Error("Status subresource write changed Spec/generation")
		}
		if after.Status.ObservedGeneration != before.Generation || len(after.Status.Conditions) != 1 || after.Status.Conditions[0].Reason != "Testing" {
			t.Error("Status subresource write did not persist independently")
		}
	})
	for _, mode := range []string{"untrusted", "unavailable"} {
		t.Run(mode+" webhook fails closed for otherwise valid Create and Update then recovers", func(t *testing.T) {
			var configuration admissionv1.ValidatingWebhookConfiguration
			key := client.ObjectKey{Name: "operator-validating-webhook"}
			if err := local.Get(ctx, key, &configuration); err != nil {
				t.Fatal("installed webhook configuration unavailable")
			}
			original := configuration.DeepCopy()
			if mode == "untrusted" {
				key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
				if err != nil {
					t.Fatal("synthetic unrelated CA key setup failed")
				}
				template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
				der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
				if err != nil {
					t.Fatal("synthetic unrelated CA setup failed")
				}
				configuration.Webhooks[0].ClientConfig.CABundle = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
			} else {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal("unavailable endpoint port setup failed")
				}
				endpoint := "https://" + listener.Addr().String() + "/validate-application"
				if err := listener.Close(); err != nil {
					t.Fatal("unavailable endpoint port release failed")
				}
				configuration.Webhooks[0].ClientConfig.URL = &endpoint
				configuration.Webhooks[0].ClientConfig.Service = nil
			}
			before, status := request(http.MethodGet, collection+"/stable", nil)
			if status != http.StatusOK {
				t.Fatal("prior valid Application unavailable")
			}
			if err := local.Update(ctx, &configuration); err != nil {
				t.Fatal("isolated webhook failure setup failed")
			}
			restore := func() {
				t.Helper()
				var actual admissionv1.ValidatingWebhookConfiguration
				if err := local.Get(ctx, key, &actual); err != nil {
					t.Fatal("webhook trust recovery Get failed")
				}
				actual.Webhooks = original.Webhooks
				if err := local.Update(ctx, &actual); err != nil {
					t.Fatal("webhook trust recovery Update failed")
				}
			}
			defer restore()
			probe := application("closed-probe-"+mode, validSpec)
			// Admission configuration propagation is asynchronous. Use dry-run
			// probes so waiting cannot accidentally persist the failure fixture.
			await := func(want int) {
				t.Helper()
				deadline := time.Now().Add(15 * time.Second)
				for {
					body, status := request(http.MethodPost, collection+"?dryRun=All", probe)
					if status == want {
						if want == http.StatusInternalServerError && !strings.Contains(string(body), "failed calling webhook") {
							t.Fatal("denial was not attributed to webhook transport/trust")
						}
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("admission propagation did not reach HTTP %d; last HTTP %d", want, status)
					}
					time.Sleep(50 * time.Millisecond)
				}
			}
			await(http.StatusInternalServerError)
			name := "closed-" + mode
			_, status = request(http.MethodPost, collection, application(name, validSpec))
			if status != http.StatusInternalServerError {
				t.Errorf("unreachable/untrusted admission Create HTTP %d; want fail-closed transport error", status)
			}
			if _, status := request(http.MethodGet, collection+"/"+name, nil); status != http.StatusNotFound {
				t.Error("fail-closed Create persisted an Application")
			}
			var update map[string]json.RawMessage
			if err := json.Unmarshal(before, &update); err != nil {
				t.Fatal(err)
			}
			update["spec"] = set("image", `"nginx:mainline"`)
			_, status = request(http.MethodPut, collection+"/stable", encode(update))
			if status != http.StatusInternalServerError {
				t.Errorf("unreachable/untrusted admission Update HTTP %d; want fail-closed transport error", status)
			}
			after, status := request(http.MethodGet, collection+"/stable", nil)
			if status != http.StatusOK {
				t.Fatal("prior valid Application unavailable after failed admission")
			}
			var a, b stored
			if json.Unmarshal(before, &a) != nil || json.Unmarshal(after, &b) != nil {
				t.Fatal("failed-admission snapshot decoding failed")
			}
			if a.Metadata.Generation != b.Metadata.Generation || !bytes.Equal(a.Spec, b.Spec) {
				t.Error("failed admission changed stored Spec or generation")
			}
			restore()
			await(http.StatusCreated)
			if _, status := request(http.MethodPost, collection, application(name, validSpec)); status != http.StatusCreated {
				t.Error("restored admission did not accept the previously blocked valid Create")
			}
			update["spec"] = set("image", `"nginx:mainline"`)
			if _, status := request(http.MethodPut, collection+"/stable", encode(update)); status != http.StatusOK {
				t.Error("restored admission did not accept the previously blocked valid Update")
			}
		})
	}
}
