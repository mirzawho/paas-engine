//go:build integration

package validationexperiment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/yaml"
)

const applications = "/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/default/applications"
const definitions = "/apis/apiextensions.k8s.io/v1/customresourcedefinitions"

type experiment struct {
	client *http.Client
	host   string
}

type storedApplication struct {
	Metadata struct {
		Generation      int64  `json:"generation"`
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
	Spec json.RawMessage `json:"spec"`
}

func startExperiment(t *testing.T) *experiment {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run the explicit pinned integration command")
	}
	environment := &envtest.Environment{}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal("experimental API server startup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("experimental API server shutdown failed")
		}
	})
	client, err := rest.HTTPClientFor(cfg)
	if err != nil {
		t.Fatal("experimental API client setup failed")
	}
	e := &experiment{client: client, host: strings.TrimRight(cfg.Host, "/")}
	raw, status := e.request(t, http.MethodGet, "/version", nil)
	if status != http.StatusOK {
		t.Fatalf("version HTTP %d: %s", status, raw)
	}
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		t.Fatal(err)
	}
	t.Logf("tested API Server %s; destination k3s v1.37.1+k3s1 shares minor 1.37, exact patch/runtime not tested here", version.GitVersion)
	return e
}

func (e *experiment) request(t *testing.T, method, path string, body []byte) ([]byte, int) {
	t.Helper()
	req, err := http.NewRequest(method, e.host+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal("request construction failed")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := e.client.Do(req)
	if err != nil {
		t.Fatal("experimental API request failed")
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal("experimental API response read failed")
	}
	return raw, response.StatusCode
}

func experimentalCRD(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "experimental", "application.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err = yaml.YAMLToJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	var crd map[string]any
	if err := json.Unmarshal(raw, &crd); err != nil {
		t.Fatal(err)
	}
	return crd
}

func crdSpecSchema(crd map[string]any) map[string]any {
	version := crd["spec"].(map[string]any)["versions"].([]any)[0].(map[string]any)
	return version["schema"].(map[string]any)["openAPIV3Schema"].(map[string]any)["properties"].(map[string]any)["spec"].(map[string]any)
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (e *experiment) install(t *testing.T) {
	t.Helper()
	raw, status := e.request(t, http.MethodPost, definitions, encode(t, experimentalCRD(t)))
	if status != http.StatusCreated {
		t.Fatalf("experimental CRD HTTP %d: %s", status, raw)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, status = e.request(t, http.MethodGet, applications, nil)
		if status == http.StatusOK {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("experimental CRD was not served before deadline")
}

func application(t *testing.T, name string, spec json.RawMessage) []byte {
	t.Helper()
	return encode(t, map[string]any{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "metadata": map[string]string{"name": name, "namespace": "default"}, "spec": spec})
}

func resourceSpec(cpu, memory string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"image":"nginx:latest","resources":{"cpu":%q,"memory":%q}}`, cpu, memory))
}

func setField(t *testing.T, base json.RawMessage, field string, value json.RawMessage) json.RawMessage {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(base, &object); err != nil {
		t.Fatal(err)
	}
	if value == nil {
		delete(object, field)
	} else {
		object[field] = value
	}
	return encode(t, object)
}

// TestQuantityValidationBeforeStorage uses real Create/Get/Update requests and
// native Quantity CEL, not a regex approximation. Other schema rules are also
// probed here; expected gaps are experimental findings rather than product RED.
func TestQuantityValidationBeforeStorage(t *testing.T) {
	e := startExperiment(t)
	e.install(t)
	valid := resourceSpec("100m", "64Mi")
	baseline, status := e.request(t, http.MethodPost, applications, application(t, "stable", valid))
	if status != http.StatusCreated {
		t.Fatalf("valid baseline HTTP %d: %s", status, baseline)
	}
	var stable storedApplication
	if err := json.Unmarshal(baseline, &stable); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		spec     json.RawMessage
		accepted bool
		gap      bool
	}{
		{"quantity-boundaries", valid, true, false},
		{"cpu-decimal-equivalent", resourceSpec("0.1", "64Mi"), true, false},
		{"cpu-exponent", resourceSpec("1e-1", "64Mi"), true, false},
		{"cpu-nano-unit", resourceSpec("100000000n", "64Mi"), true, false},
		{"memory-decimal-bytes", resourceSpec("100m", "67108864"), true, false},
		{"cpu-below", resourceSpec("99m", "64Mi"), false, false},
		{"cpu-zero", resourceSpec("0", "64Mi"), false, false},
		{"cpu-negative", resourceSpec("-100m", "64Mi"), false, false},
		{"cpu-malformed", resourceSpec("not-a-quantity", "64Mi"), false, false},
		{"cpu-empty", resourceSpec("", "64Mi"), false, false},
		{"memory-below", resourceSpec("100m", "63Mi"), false, false},
		{"memory-zero", resourceSpec("100m", "0"), false, false},
		{"memory-negative", resourceSpec("100m", "-64Mi"), false, false},
		{"memory-malformed-unit", resourceSpec("100m", "64MB"), false, false},
		{"memory-empty", resourceSpec("100m", ""), false, false},
		{"cpu-null", json.RawMessage(`{"image":"nginx","resources":{"cpu":null,"memory":"64Mi"}}`), false, false},
		{"memory-null", json.RawMessage(`{"image":"nginx","resources":{"cpu":"100m","memory":null}}`), false, false},
		{"cpu-missing", json.RawMessage(`{"image":"nginx","resources":{"memory":"64Mi"}}`), false, false},
		{"memory-missing", json.RawMessage(`{"image":"nginx","resources":{"cpu":"100m"}}`), false, false},
		{"resources-null", setField(t, valid, "resources", json.RawMessage(`null`)), false, false},
		{"resources-missing", setField(t, valid, "resources", nil), false, false},
		{"image-null", setField(t, valid, "image", json.RawMessage(`null`)), false, false},
		{"image-missing", setField(t, valid, "image", nil), false, false},
		{"image-empty", setField(t, valid, "image", json.RawMessage(`""`)), false, false},
		{"image-wrong-type", setField(t, valid, "image", json.RawMessage(`42`)), false, false},
		{"image-syntax-gap", setField(t, valid, "image", json.RawMessage(`"bad image"`)), true, true},
		{"port-minimum", setField(t, valid, "port", json.RawMessage(`1`)), true, false},
		{"port-maximum", setField(t, valid, "port", json.RawMessage(`65535`)), true, false},
		{"port-zero", setField(t, valid, "port", json.RawMessage(`0`)), false, false},
		{"port-negative", setField(t, valid, "port", json.RawMessage(`-1`)), false, false},
		{"port-too-high", setField(t, valid, "port", json.RawMessage(`65536`)), false, false},
		{"port-fractional", setField(t, valid, "port", json.RawMessage(`1.5`)), false, false},
		{"port-string", setField(t, valid, "port", json.RawMessage(`"80"`)), false, false},
		{"port-null-gap", setField(t, valid, "port", json.RawMessage(`null`)), true, true},
		{"domain-empty", setField(t, valid, "domain", json.RawMessage(`""`)), true, false},
		{"domain-null", setField(t, valid, "domain", json.RawMessage(`null`)), true, false},
		{"domain-with-port", setField(t, setField(t, valid, "port", json.RawMessage(`80`)), "domain", json.RawMessage(`"app.example.test"`)), true, false},
		{"domain-without-port", setField(t, valid, "domain", json.RawMessage(`"app.example.test"`)), false, false},
		{"domain-protocol", setField(t, setField(t, valid, "port", json.RawMessage(`80`)), "domain", json.RawMessage(`"http://app.example.test"`)), false, false},
		{"domain-path", setField(t, setField(t, valid, "port", json.RawMessage(`80`)), "domain", json.RawMessage(`"app.example.test/path"`)), false, false},
		{"env-missing-value", setField(t, valid, "env", json.RawMessage(`[{"secret":true}]`)), true, false},
		{"env-name-missing-gap", setField(t, valid, "env", json.RawMessage(`[{"value":"text"}]`)), true, true},
		{"env-name-invalid-gap", setField(t, valid, "env", json.RawMessage(`[{"name":"A=B","value":"text"}]`)), true, true},
		{"env-not-list", setField(t, valid, "env", json.RawMessage(`{}`)), false, false},
		{"overwrite-nonboolean", setField(t, valid, "env", json.RawMessage(`[{"name":"X","value":1,"overwrite":"true"}]`)), false, false},
		{"overwrite-null-gap", setField(t, valid, "env", json.RawMessage(`[{"name":"X","value":1,"overwrite":null}]`)), true, true},
		{"secret-object-gap", setField(t, valid, "env", json.RawMessage(`[{"name":"X","value":1,"secret":{}}]`)), true, true},
		{"secret-array-gap", setField(t, valid, "env", json.RawMessage(`[{"name":"X","value":1,"secret":[]}]`)), true, true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name := fmt.Sprintf("case-%d", i)
			response, status := e.request(t, http.MethodPost, applications, application(t, name, tc.spec))
			if tc.accepted {
				if status != http.StatusCreated {
					t.Fatalf("expected accepted experiment input; HTTP %d: %s", status, response)
				}
				if tc.gap {
					t.Log("GAP: contract-invalid input accepted by experimental schema; final enforcement unresolved")
				} else {
					t.Log("accepted and persisted")
				}
				return
			}
			if status != http.StatusUnprocessableEntity {
				t.Fatalf("expected validation rejection; HTTP %d: %s", status, response)
			}
			_, getStatus := e.request(t, http.MethodGet, applications+"/"+name, nil)
			if getStatus != http.StatusNotFound {
				t.Fatalf("rejected Create Get HTTP %d; expected absence", getStatus)
			}
			var update map[string]json.RawMessage
			if err := json.Unmarshal(baseline, &update); err != nil {
				t.Fatal(err)
			}
			update["spec"] = tc.spec
			_, updateStatus := e.request(t, http.MethodPut, applications+"/stable", encode(t, update))
			if updateStatus != http.StatusUnprocessableEntity {
				t.Fatalf("invalid Update HTTP %d", updateStatus)
			}
			after, status := e.request(t, http.MethodGet, applications+"/stable", nil)
			if status != http.StatusOK {
				t.Fatalf("stored valid Get HTTP %d", status)
			}
			var actual storedApplication
			if err := json.Unmarshal(after, &actual); err != nil {
				t.Fatal(err)
			}
			if actual.Metadata.Generation != stable.Metadata.Generation || !bytes.Equal(actual.Spec, stable.Spec) {
				t.Fatal("rejected Update changed prior stored Spec or generation")
			}
			t.Log("Create rejected before persistence; rejected Update preserved stored Spec and generation; runtime execution not tested")
		})
	}
}

// TestRoundTripHeterogeneousEnvironmentValues observes raw JSON round trips.
// A changed number is a reported schema/API limitation, never hidden by float64
// conversion inside the test client.
func TestRoundTripHeterogeneousEnvironmentValues(t *testing.T) {
	e := startExperiment(t)
	e.install(t)
	input := json.RawMessage(`[
 {"name":"MISSING"}, {"name":"NULL","value":null}, {"name":"EMPTY","value":""},
 {"name":"STRING","value":"text"}, {"name":"BOOL","value":false},
 {"name":"BIG","value":9007199254740993}, {"name":"BEYOND_INT64","value":9223372036854775809},
 {"name":"DECIMAL","value":1.0000000000000000000000000000000001},
 {"name":"ARRAY","value":[9007199254740993,null,""]}, {"name":"OBJECT","value":{"n":9007199254740993}},
 {"name":"DUP","value":1,"secret":true}, {"name":"DUP","value":2,"secret":1},
 {"name":"DUP","value":3,"secret":"true"}, {"name":"DUP","value":4,"secret":null},
 {"name":"FALSE","value":5,"secret":false}, {"name":"ZERO","value":6,"secret":0},
 {"name":"STRING_ONE","value":7,"secret":"1"}, {"name":"OVERWRITE","value":8,"overwrite":true}
 ]`)
	before := setField(t, resourceSpec("100m", "64Mi"), "env", input)
	created, status := e.request(t, http.MethodPost, applications, application(t, "roundtrip", before))
	if status != http.StatusCreated {
		t.Fatalf("roundtrip Create HTTP %d: %s", status, created)
	}
	got, status := e.request(t, http.MethodGet, applications+"/roundtrip", nil)
	if status != http.StatusOK {
		t.Fatalf("roundtrip Get HTTP %d", status)
	}
	var object struct {
		Spec struct {
			Env    []map[string]json.RawMessage `json:"env"`
			Port   json.RawMessage              `json:"port"`
			Domain json.RawMessage              `json:"domain"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(got, &object); err != nil {
		t.Fatal(err)
	}
	var wanted []map[string]json.RawMessage
	if err := json.Unmarshal(input, &wanted); err != nil {
		t.Fatal(err)
	}
	if len(object.Spec.Env) != len(wanted) {
		t.Fatalf("env length changed: %d != %d", len(object.Spec.Env), len(wanted))
	}
	for i, item := range wanted {
		actual := object.Spec.Env[i]
		if !bytes.Equal(actual["name"], item["name"]) {
			t.Fatalf("env order changed at %d", i)
		}
		for _, field := range []string{"value", "secret"} {
			want, wantPresent := item[field]
			got, gotPresent := actual[field]
			if wantPresent != gotPresent {
				t.Errorf("%s field presence changed for item %d", field, i)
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
				t.Logf("LIMITATION item %d %s raw input %s -> raw Get %s", i, field, a.Bytes(), b.Bytes())
			} else {
				t.Logf("preserved item %d %s: %s", i, field, a.Bytes())
			}
		}
		expectedOverwrite := item["overwrite"]
		if expectedOverwrite == nil {
			expectedOverwrite = json.RawMessage("false")
		}
		if !bytes.Equal(actual["overwrite"], expectedOverwrite) {
			t.Errorf("overwrite default/presence mismatch at item %d", i)
		}
	}
	if object.Spec.Port != nil || object.Spec.Domain != nil {
		t.Error("unexpected port/domain defaults")
	}
	// Valid raw update reuses the server resourceVersion, with reversed order.
	var update map[string]json.RawMessage
	if err := json.Unmarshal(got, &update); err != nil {
		t.Fatal(err)
	}
	for left, right := 0, len(wanted)-1; left < right; left, right = left+1, right-1 {
		wanted[left], wanted[right] = wanted[right], wanted[left]
	}
	update["spec"] = setField(t, resourceSpec("0.1", "64Mi"), "env", encode(t, wanted))
	response, status := e.request(t, http.MethodPut, applications+"/roundtrip", encode(t, update))
	if status != http.StatusOK {
		t.Fatalf("valid raw Update HTTP %d: %s", status, response)
	}
	var after storedApplication
	if err := json.Unmarshal(response, &after); err != nil {
		t.Fatal(err)
	}
	if after.Metadata.Generation != 2 {
		t.Fatalf("valid update generation = %d; want 2", after.Metadata.Generation)
	}
	updated, status := e.request(t, http.MethodGet, applications+"/roundtrip", nil)
	if status != http.StatusOK {
		t.Fatalf("updated Get HTTP %d", status)
	}
	// Decode into fresh maps: json.Unmarshal merges existing map keys otherwise.
	object.Spec.Env = nil
	if err := json.Unmarshal(updated, &object); err != nil {
		t.Fatal(err)
	}
	if len(object.Spec.Env) != len(wanted) {
		t.Fatal("valid Update changed env list length")
	}
	for i, item := range wanted {
		actual := object.Spec.Env[i]
		if !bytes.Equal(actual["name"], item["name"]) {
			t.Fatalf("valid Update changed order at item %d", i)
		}
		for _, field := range []string{"value", "secret"} {
			want, wantPresent := item[field]
			got, gotPresent := actual[field]
			if wantPresent != gotPresent {
				t.Errorf("valid Update changed %s presence at item %d", field, i)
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
				t.Logf("LIMITATION valid Update item %d %s raw input %s -> raw Get %s", i, field, a.Bytes(), b.Bytes())
			}
		}
	}
	t.Logf("valid update generation %d; reversed list order and presence checked after Get; no controller execution", after.Metadata.Generation)
}

// TestEvaluateCELAccessToPolymorphicFields attempts CRD installation rather than
// assuming preserved unknown JSON fields are available to CEL.
func TestEvaluateCELAccessToPolymorphicFields(t *testing.T) {
	e := startExperiment(t)
	for _, tc := range []struct{ name, rule string }{
		{"conditional-value-name", "!has(self.value) || (has(self.name) && self.name.matches('^[A-Za-z_][A-Za-z0-9_]*$'))"},
		{"secret-kind", "!has(self.secret) || type(self.secret) == bool || type(self.secret) == int || type(self.secret) == double || type(self.secret) == string || self.secret == null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			crd := experimentalCRD(t)
			env := crdSpecSchema(crd)["properties"].(map[string]any)["env"].(map[string]any)
			env["items"].(map[string]any)["x-kubernetes-validations"] = []any{map[string]any{"rule": tc.rule, "message": "experimental polymorphic field constraint"}}
			raw, status := e.request(t, http.MethodPost, definitions, encode(t, crd))
			if status == http.StatusCreated {
				t.Fatal("CEL schema unexpectedly accepted: revise experiment to exercise the admitted rule before drawing a conclusion")
			}
			if status != http.StatusUnprocessableEntity {
				t.Fatalf("unexpected CRD result HTTP %d: %s", status, raw)
			}
			var response struct {
				Details struct {
					Causes []struct {
						Message string `json:"message"`
					} `json:"causes"`
				} `json:"details"`
			}
			if err := json.Unmarshal(raw, &response); err != nil {
				t.Fatal(err)
			}
			messages := []string{}
			for _, cause := range response.Details.Causes {
				messages = append(messages, cause.Message)
			}
			joined := strings.Join(messages, "; ")
			if !strings.Contains(joined, "undefined field") && !strings.Contains(joined, "undeclared reference") {
				t.Fatalf("CRD rejected for unexpected cause: %s", joined)
			}
			t.Logf("CEL access unsupported by this preserved-unknown schema: %s", joined)
		})
	}
	t.Run("secret-multiple-types-structural-schema", func(t *testing.T) {
		crd := experimentalCRD(t)
		env := crdSpecSchema(crd)["properties"].(map[string]any)["env"].(map[string]any)
		secret := env["items"].(map[string]any)["properties"].(map[string]any)["secret"].(map[string]any)
		secret["anyOf"] = []any{
			map[string]any{"type": "boolean"}, map[string]any{"type": "number"}, map[string]any{"type": "string"},
		}
		raw, status := e.request(t, http.MethodPost, definitions, encode(t, crd))
		if status == http.StatusCreated {
			t.Fatal("multi-type schema unexpectedly accepted: exercise its data rules before concluding")
		}
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("multi-type CRD HTTP %d: %s", status, raw)
		}
		var response struct {
			Details struct {
				Causes []struct {
					Message string `json:"message"`
				} `json:"causes"`
			} `json:"details"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatal(err)
		}
		for _, cause := range response.Details.Causes {
			t.Logf("multi-type structural-schema limitation: %s", cause.Message)
		}
	})
	// Confirm JSON helper uses raw numeric values rather than float64.
	var numeric map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`{"n":9007199254740993}`), &numeric); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(numeric["n"], json.RawMessage("9007199254740993")) {
		t.Fatal("test client changed numeric bytes")
	}
}
