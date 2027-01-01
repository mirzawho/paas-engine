package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	cert "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	clientpkg "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metrics "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
	"sigs.k8s.io/yaml"
)

const endpoint = "/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/default/applications"

type object struct {
	APIVersion string            `json:"apiVersion"`
	Kind       string            `json:"kind"`
	Metadata   metav1.ObjectMeta `json:"metadata"`
	Spec       map[string]any    `json:"spec"`
}

func decode(t *testing.T, data []byte) object {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var result object
	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

func request(t *testing.T, r *rest.Request, body *object) (object, error) {
	t.Helper()
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r.Body(raw).SetHeader("Content-Type", "application/json")
	}
	data, err := r.SetHeader("Accept", "application/json").Do(t.Context()).Raw()
	if err != nil {
		return object{}, err
	}
	return decode(t, data), nil
}

func sample(t *testing.T, name, extra string) object {
	t.Helper()
	obj := object{APIVersion: "paas.mhmirzaei.ir/v1alpha1", Kind: "Application", Metadata: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: map[string]any{"image": "nginx:stable", "resources": map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "64Mi"}, "limits": map[string]any{"cpu": "250m", "memory": "128Mi"}}}}
	if extra != "" {
		decoder := json.NewDecoder(strings.NewReader("{" + strings.TrimPrefix(extra, ",") + "}"))
		decoder.UseNumber()
		if err := decoder.Decode(&obj.Spec); err != nil {
			t.Fatal(err)
		}
	}
	return obj
}

func fixture(t *testing.T, name string) object {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "testdata", "contracts", name))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := yaml.YAMLToJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	obj := decode(t, raw)
	obj.Metadata.Namespace = "default"
	return obj
}

func startAPI(t *testing.T, path string) (*envtest.Environment, *rest.Config, *kubernetes.Clientset) {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("set KUBEBUILDER_ASSETS or run make test-integration")
	}
	useExisting := false
	env := &envtest.Environment{UseExistingCluster: &useExisting, CRDDirectoryPaths: []string{path}, ErrorIfCRDPathMissing: true, ControlPlaneStartTimeout: 60 * time.Second}
	cfg, err := env.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := env.Stop(); err != nil {
			t.Error(err)
		}
	})
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	version, err := client.Discovery().ServerVersion()
	if err != nil {
		t.Fatal(err)
	}
	if version.GitVersion != "v1.37.0" {
		t.Fatalf("unexpected server %s", version.GitVersion)
	}
	t.Log("API server", version.GitVersion)
	return env, cfg, client
}

func TestSchemaSpike(t *testing.T) {
	_, cfg, client := startAPI(t, "v1alpha1")
	if _, err := client.Discovery().ServerResourcesForGroupVersion("cert-manager.io/v1"); !apierrors.IsNotFound(err) {
		t.Fatalf("expected no cert-manager API, got %v", err)
	}
	t.Run("http-only", func(t *testing.T) {
		scheme := runtime.NewScheme()
		if err := corev1.AddToScheme(scheme); err != nil {
			t.Fatal(err)
		}
		if err := cert.AddToScheme(scheme); err != nil {
			t.Fatal(err)
		}
		mgr, err := ctrl.NewManager(cfg, ctrl.Options{Scheme: scheme, Metrics: metrics.Options{BindAddress: "0"}, HealthProbeBindAddress: "0"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		done := make(chan error, 1)
		go func() { done <- mgr.Start(ctx) }()
		defer func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		}()
		if !mgr.GetCache().WaitForCacheSync(ctx) {
			t.Fatal("manager did not start")
		}
		var ns corev1.Namespace
		if err := mgr.GetClient().Get(ctx, clientpkg.ObjectKey{Name: "default"}, &ns); err != nil {
			t.Fatal(err)
		}
	})
	r := client.Discovery().RESTClient()
	t.Run("schema-only", func(t *testing.T) {
		for name, extra := range map[string]string{
			"unknown":        `,"future":true`,
			"unknown-child":  `,"probe":{"startup":{"path":"/","headers":[]}},"port":80`,
			"null-port":      `,"port":null`,
			"null-overwrite": `,"env":[{"name":"A","overwrite":null}]`,
			"removed-secret": `,"env":[{"name":"A","secret":null}]`,
			"nested-unknown": `,"resources":{"requests":{"cpu":"100m","memory":"64Mi","extra":true},"limits":{"cpu":"250m","memory":"128Mi"}}}`,
			"nul":            `,"env":[{"name":"A","value":"\u0000"}]`,
		} {
			input := sample(t, "schema-"+name, extra)
			created, err := request(t, r.Post().AbsPath(endpoint), &input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(created.Spec, input.Spec) {
				t.Fatalf("%s was pruned", name)
			}
		}
	})
	installAdmission(t, cfg, []string{"applications"}, func(req admission.Request) string { return checkSpec(req.Object.Raw) })
	t.Run("fixtures", func(t *testing.T) {
		zero := sample(t, "zero-replicas", `,"replicas":0`)
		out, err := request(t, r.Post().AbsPath(endpoint), &zero)
		if err != nil || !reflect.DeepEqual(out.Spec, zero.Spec) {
			t.Fatal("zero replicas changed", err)
		}

		for _, name := range []string{"worker.yaml", "application.yaml"} {
			input := fixture(t, name)
			if name == "application.yaml" {
				// The experiment does not cover registry access or rollout strategy.
				delete(input.Spec, "strategy")
				delete(input.Spec, "registrySecret")
			}
			out, err := request(t, r.Post().AbsPath(endpoint), &input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(out.Spec, input.Spec) {
				t.Fatalf("fixture changed: %s", name)
			}
		}
		for _, name := range []string{"invalid-domain-without-port.yaml", "invalid-probe-without-port.yaml", "invalid-replicas.yaml"} {
			input := fixture(t, name)
			if _, err := request(t, r.Post().AbsPath(endpoint), &input); !apierrors.IsInvalid(err) {
				t.Fatalf("%s: %v", name, err)
			}
		}
		data, err := os.ReadFile("../testdata/contracts/invalid-overwrite.json")
		if err != nil {
			t.Fatal(err)
		}
		var invalid struct {
			Env []map[string]any `json:"env"`
		}
		if err := json.Unmarshal(data, &invalid); err != nil {
			t.Fatal(err)
		}
		input := sample(t, "fixture-overwrite", "")
		input.Spec["env"] = invalid.Env
		if _, err := request(t, r.Post().AbsPath(endpoint), &input); !apierrors.IsInvalid(err) {
			t.Fatalf("invalid-overwrite.json: %v", err)
		}
	})
	t.Run("unknown-root", func(t *testing.T) {
		raw := []byte(`{"apiVersion":"paas.mhmirzaei.ir/v1alpha1","kind":"Application","metadata":{"name":"unknown-root","namespace":"default"},"spec":{"image":"nginx","resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}},"future":true}`)
		_, err := r.Post().AbsPath(endpoint).Body(raw).SetHeader("Content-Type", "application/json").Do(t.Context()).Raw()
		if !apierrors.IsForbidden(err) {
			t.Fatalf("expected webhook denial, got %v", err)
		}
		if _, err := request(t, r.Get().AbsPath(endpoint, "unknown-root"), nil); !apierrors.IsNotFound(err) {
			t.Fatal("unknown root property persisted")
		}
	})
	t.Run("persistence", func(t *testing.T) {
		input := sample(t, "roundtrip", `,
   "env":[
    {"name":"DUP","value":true},
    {"name":"DUP"},
    {"name":"DUP","value":null},
    {"name":"DUP","value":""},
    {"name":"NUMBER","value":9007199254740993},
    {"name":"JSON","value":[false,{"key":"\u0000","number":9007199254740993,"secret":"ordinary nested data"}]}
   ],
   "envFrom":[{"configMapRef":{"name":"first"}},{"secretRef":{"name":"second"}}]`)
		saved, err := request(t, r.Post().AbsPath(endpoint), &input)
		if err != nil {
			t.Fatal(err)
		}
		verify := func(verb string, got object) {
			t.Helper()
			if !reflect.DeepEqual(got.Spec, input.Spec) {
				t.Fatalf("%s changed spec", verb)
			}
		}
		verify("create", saved)
		fetched, err := request(t, r.Get().AbsPath(endpoint, "roundtrip"), nil)
		if err != nil {
			t.Fatal(err)
		}
		verify("get", fetched)
		input.Spec["resources"] = map[string]any{
			"requests": map[string]any{"cpu": "0.1", "memory": "67108864"},
			"limits":   map[string]any{"cpu": "100m", "memory": "64Mi"},
		}
		input.Spec["port"] = json.Number("80")
		input.Spec["domain"] = "web.example.test"
		input.Spec["probe"] = map[string]any{"readiness": map[string]any{"path": "/ready"}}
		fetched.Spec = input.Spec
		updated, err := request(t, r.Put().AbsPath(endpoint, "roundtrip"), &fetched)
		if err != nil {
			t.Fatal(err)
		}
		verify("update", updated)
		fetched, err = request(t, r.Get().AbsPath(endpoint, "roundtrip"), nil)
		if err != nil {
			t.Fatal(err)
		}
		verify("get after update", fetched)
	})
	t.Run("invalid", func(t *testing.T) {
		valid := sample(t, "valid", "")
		saved, err := request(t, r.Post().AbsPath(endpoint), &valid)
		if err != nil {
			t.Fatal(err)
		}
		check := func(t *testing.T, bad object, denied func(error) bool) {
			t.Helper()
			name := bad.Metadata.Name
			if _, err := request(t, r.Post().AbsPath(endpoint), &bad); !denied(err) {
				t.Fatalf("invalid create: %v", err)
			}
			if _, err := request(t, r.Get().AbsPath(endpoint, name), nil); !apierrors.IsNotFound(err) {
				t.Fatal("invalid create persisted")
			}
			bad.Metadata = saved.Metadata
			if _, err := request(t, r.Put().AbsPath(endpoint, "valid"), &bad); !denied(err) {
				t.Fatalf("invalid update: %v", err)
			}
			stored, err := request(t, r.Get().AbsPath(endpoint, "valid"), nil)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Metadata.Generation != saved.Metadata.Generation || !reflect.DeepEqual(stored.Spec, saved.Spec) {
				t.Fatal("invalid update changed stored object")
			}
		}
		for name, extra := range map[string]string{
			"port-zero":           `,"port":0`,
			"port-high":           `,"port":65536`,
			"domain-without-port": `,"domain":"web.example.test"`,
			"probe-without-port":  `,"probe":{"startup":{"path":"/"}}`,
			"relative-path":       `,"port":80,"probe":{"readiness":{"path":"ready"}}`,
			"overwrite":           `,"env":[{"name":"A","value":"demo","overwrite":1}]`,
			"source":              `,"envFrom":[{}]`,

			"negative-replicas":      `,"replicas":-1`,
			"fractional-replicas":    `,"replicas":1.5`,
			"string-replicas":        `,"replicas":"3"`,
			"overflow-replicas":      `,"replicas":2147483648`,
			"readiness-without-port": `,"probe":{"readiness":{"path":"/"}}`,
			"empty-image":            `,"image":""`,
			"missing-requests":       `,"resources":{"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"missing-limits":         `,"resources":{"requests":{"cpu":"100m","memory":"64Mi"}}`,
			"missing-cpu":            `,"resources":{"requests":{"memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"missing-memory":         `,"resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m"}}`,
			"null-request":           `,"resources":{"requests":{"cpu":"100m","memory":null},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"null-limit":             `,"resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":null,"memory":"128Mi"}}`,
			"legacy-resources":       `,"resources":{"cpu":"100m","memory":"64Mi"}`,
			"numeric-cpu":            `,"resources":{"requests":{"cpu":1,"memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
		} {
			t.Run(name, func(t *testing.T) { check(t, sample(t, name, extra), apierrors.IsInvalid) })
		}
		t.Run("missing-image", func(t *testing.T) {
			input := sample(t, "missing-image", "")
			delete(input.Spec, "image")
			check(t, input, apierrors.IsInvalid)
		})
		for name, extra := range map[string]string{
			"null-port":               `,"port":null`,
			"future-field":            `,"future":true`,
			"uppercase-port":          `,"Port":80`,
			"null-replicas":           `,"replicas":null`,
			"null-path":               `,"probe":{"startup":null},"port":80`,
			"null-source":             `,"envFrom":[{"configMapRef":null,"secretRef":{"name":"shared"}}]`,
			"unknown-child":           `,"probe":{"startup":{"path":"/","headers":[]}},"port":80`,
			"unknown-resource":        `,"resources":{"requests":{"cpu":"100m","memory":"64Mi","disk":"1Gi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"unknown-env":             `,"env":[{"name":"A","extra":true}]`,
			"unknown-source":          `,"envFrom":[{"secretRef":{"name":"shared","namespace":"other"}}]`,
			"null-overwrite":          `,"env":[{"name":"A","overwrite":null}]`,
			"bad-image":               `,"image":"bad image"`,
			"state":                   `,"state":"running"`,
			"enabled":                 `,"enabled":true`,
			"running":                 `,"running":true`,
			"stopped":                 `,"stopped":true`,
			"suspend":                 `,"suspend":true`,
			"suspended":               `,"suspended":true`,
			"paused":                  `,"paused":true`,
			"removed-secret":          `,"env":[{"name":"A","secret":true}]`,
			"removed-secret-null":     `,"env":[{"name":"A","secret":null}]`,
			"removed-secret-number":   `,"env":[{"name":"A","secret":1}]`,
			"removed-secret-string":   `,"env":[{"name":"A","secret":"true"}]`,
			"removed-secret-no-value": `,"env":[{"name":"A","secret":false}]`,
			"removed-secret-object":   `,"env":[{"name":"A","secret":{}}]`,
			"removed-secret-false":    `,"env":[{"name":"A","secret":false}]`,
			"mixed-resources":         `,"resources":{"cpu":"100m","requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"bad-limit":               `,"resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"invalid"}}`,
			"zero-limit":              `,"resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"0","memory":"128Mi"}}`,
			"negative-limit":          `,"resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"-1Mi"}}`,
			"cpu-over-limit":          `,"resources":{"requests":{"cpu":"0.5","memory":"64Mi"},"limits":{"cpu":"499m","memory":"128Mi"}}`,
			"memory-over-limit":       `,"resources":{"requests":{"cpu":"100m","memory":"128Mi"},"limits":{"cpu":"250m","memory":"134217727"}}`,
			"bad-quantity":            `,"resources":{"requests":{"cpu":"bad","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"zero-request":            `,"resources":{"requests":{"cpu":"0","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"low-cpu":                 `,"resources":{"requests":{"cpu":"99m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"low-memory":              `,"resources":{"requests":{"cpu":"100m","memory":"63Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}`,
			"nul":                     `,"env":[{"name":"A","value":"\u0000"}]`,
			"bad-name":                `,"env":[{"name":"a=b","value":"test"}]`,
		} {
			t.Run(name, func(t *testing.T) { check(t, sample(t, name, extra), apierrors.IsForbidden) })
		}
	})
	t.Run("invalid-utf8-wire", func(t *testing.T) {
		raw := []byte(`{"apiVersion":"paas.mhmirzaei.ir/v1alpha1","kind":"Application","metadata":{"name":"invalid-utf8","namespace":"default"},"spec":{"image":"nginx","resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}},"env":[{"name":"A","value":"` + "\xff" + `"}]}}`)
		data, err := r.Post().AbsPath(endpoint).Body(raw).SetHeader("Content-Type", "application/json").Do(t.Context()).Raw()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte("\uFFFD")) {
			t.Fatal("unexpected encoding behavior")
		}
		t.Log("invalid UTF-8 was replaced before admission")
	})
	t.Run("keys", func(t *testing.T) {
		for i, key := range []string{"OK", "1START", ".key", "_KEY", "FOO-BAR", "a.b", "..bad", ".", "a b", "a=b", "é", strings.Repeat("x", 253), strings.Repeat("x", 254)} {
			valid := len(validation.IsConfigMapKey(key)) == 0
			_, err := client.CoreV1().ConfigMaps("default").Create(t.Context(), &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("keys-%d", i)}, Data: map[string]string{key: "data"}}, metav1.CreateOptions{})
			if valid && err != nil || !valid && !apierrors.IsInvalid(err) {
				t.Fatalf("ConfigMap key %q: %v", key, err)
			}
			if valid && len(validation.IsRelaxedEnvVarName(key)) != 0 {
				t.Fatal("valid key rejected by relaxed environment rule")
			}
			input := sample(t, fmt.Sprintf("env-key-%d", i), "")
			input.Spec["env"] = []map[string]string{{"name": key, "value": "sample"}}
			_, err = request(t, r.Post().AbsPath(endpoint), &input)
			if valid && err != nil || !valid && !apierrors.IsForbidden(err) {
				t.Fatalf("env key %q: %v", key, err)
			}
		}
	})
}

func TestInputParsing(t *testing.T) {
	for name, raw := range map[string]string{
		"invalid-utf8": `{"spec":{"image":"` + "\xff" + `"}}`,
		"malformed":    `{"spec":`,
	} {
		if checkSpec([]byte(raw)) == "" {
			t.Errorf("%s unexpectedly accepted", name)
		}
	}
	for _, raw := range []string{
		`{"spec":{"image":"nginx:missing","resources":{"requests":{"cpu":"0.1","memory":"67108864"},"limits":{"cpu":"100m","memory":"64Mi"}}}}`,
		`{"spec":{"image":"nginx:stable","resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}},"env":[{"name":"1START","value":{"nested":"\u0000"}}]}}`,
	} {
		if reason := checkSpec([]byte(raw)); reason != "" {
			t.Error(reason)
		}
	}
}
