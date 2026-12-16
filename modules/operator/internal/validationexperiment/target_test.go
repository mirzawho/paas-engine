//go:build integration && k3s

package validationexperiment

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// TestTargetKubernetesNumericRoundTrip is opt-in live research. It never uses the
// default context, installs no Application CRD, and cleans up only objects whose
// creation succeeded in this run with matching UID preconditions.
func TestTargetKubernetesNumericRoundTrip(t *testing.T) {
	contextName := os.Getenv("PHASE1_K3S_CONTEXT")
	if contextName == "" {
		t.Fatal("PHASE1_K3S_CONTEXT must explicitly identify the approved local k3s target")
	}
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	config := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: contextName})
	cfg, err := config.ClientConfig()
	if err != nil {
		t.Fatal("explicit target client configuration unavailable")
	}
	endpoint, err := url.Parse(cfg.Host)
	if err != nil || (endpoint.Hostname() != "localhost" && endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "::1") {
		t.Fatal("this bounded experiment requires a loopback local target")
	}
	cfg.Timeout = 15 * time.Second
	client, err := rest.HTTPClientFor(cfg)
	if err != nil {
		t.Fatal("explicit target HTTP client unavailable")
	}
	e := &experiment{client: client, host: strings.TrimRight(cfg.Host, "/")}
	raw, status := e.request(t, http.MethodGet, "/version", nil)
	if status != http.StatusOK {
		t.Fatalf("target version HTTP %d", status)
	}
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		t.Fatal(err)
	}
	if version.GitVersion != "v1.37.1+k3s1" {
		t.Fatal("target version differs from the specifically approved research baseline")
	}
	t.Logf("actual local target API Server %s", version.GitVersion)

	const name = "numericprobes.phase1-research.example.test"
	const namespace = "phase1-acceptance"
	const collection = "/apis/phase1-research.example.test/v1alpha1/namespaces/phase1-acceptance/numericprobes"
	crdPath := definitions + "/" + name
	_, status = e.request(t, http.MethodGet, crdPath, nil)
	if status != http.StatusNotFound {
		t.Fatalf("isolated research CRD must be absent before creation; HTTP %d; existing resources left unchanged", status)
	}
	_, status = e.request(t, http.MethodGet, "/api/v1/namespaces/"+namespace, nil)
	if status == http.StatusNotFound {
		body := encode(t, map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]string{"name": namespace}})
		_, status = e.request(t, http.MethodPost, "/api/v1/namespaces", body)
		if status != http.StatusCreated {
			t.Fatalf("synthetic namespace creation HTTP %d", status)
		}
		t.Log("created synthetic acceptance namespace; namespace intentionally retained")
	} else if status != http.StatusOK {
		t.Fatalf("synthetic namespace lookup HTTP %d", status)
	}
	crd := map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
		"metadata": map[string]string{"name": name},
		"spec": map[string]any{
			"group": "phase1-research.example.test", "scope": "Namespaced",
			"names": map[string]string{"plural": "numericprobes", "singular": "numericprobe", "kind": "NumericProbe"},
			"versions": []any{map[string]any{"name": "v1alpha1", "served": true, "storage": true,
				"schema": map[string]any{"openAPIV3Schema": map[string]any{"type": "object", "properties": map[string]any{
					"spec": map[string]any{"type": "object", "properties": map[string]any{
						"values": map[string]any{"type": "array", "items": map[string]any{"nullable": true, "x-kubernetes-preserve-unknown-fields": true}},
					}},
				}}},
			}},
		},
	}
	created, status := e.request(t, http.MethodPost, definitions, encode(t, crd))
	if status != http.StatusCreated {
		t.Fatalf("isolated research CRD creation HTTP %d", status)
	}
	crdUID := createdUID(t, created)
	t.Cleanup(func() { deleteCreatedProbe(t, e, crdPath, crdUID) })
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, status = e.request(t, http.MethodGet, collection, nil)
		if status == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("isolated research API did not become served; HTTP %d", status)
		}
		time.Sleep(100 * time.Millisecond)
	}
	inputs := []json.RawMessage{
		json.RawMessage("9007199254740993"),
		json.RawMessage("9223372036854775809"),
		json.RawMessage("1.0000000000000000000000000000000001"),
	}
	probe := map[string]any{
		"apiVersion": "phase1-research.example.test/v1alpha1", "kind": "NumericProbe",
		"metadata": map[string]string{"name": "numeric-roundtrip", "namespace": namespace},
		"spec":     map[string]any{"values": inputs},
	}
	created, status = e.request(t, http.MethodPost, collection, encode(t, probe))
	if status != http.StatusCreated {
		t.Fatalf("numeric probe Create HTTP %d", status)
	}
	probeUID := createdUID(t, created)
	path := collection + "/numeric-roundtrip"
	t.Cleanup(func() { deleteCreatedProbe(t, e, path, probeUID) })
	got, status := e.request(t, http.MethodGet, path, nil)
	if status != http.StatusOK {
		t.Fatalf("numeric probe Get HTTP %d", status)
	}
	observeTargetNumbers(t, "Create/Get", got, inputs, 1)
	var update map[string]json.RawMessage
	if err := json.Unmarshal(got, &update); err != nil {
		t.Fatal(err)
	}
	reversed := []json.RawMessage{inputs[2], inputs[1], inputs[0]}
	update["spec"] = encode(t, map[string]any{"values": reversed})
	_, status = e.request(t, http.MethodPut, path, encode(t, update))
	if status != http.StatusOK {
		t.Fatalf("numeric probe valid Update HTTP %d", status)
	}
	got, status = e.request(t, http.MethodGet, path, nil)
	if status != http.StatusOK {
		t.Fatalf("updated numeric probe Get HTTP %d", status)
	}
	observeTargetNumbers(t, "Update/Get", got, reversed, 2)
}

func createdUID(t *testing.T, raw []byte) string {
	t.Helper()
	var object struct {
		Metadata struct {
			UID string `json:"uid"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	if object.Metadata.UID == "" {
		t.Fatal("created object missing UID; safe cleanup cannot be established")
	}
	return object.Metadata.UID
}

func deleteCreatedProbe(t *testing.T, e *experiment, path, uid string) {
	t.Helper()
	raw, status := e.request(t, http.MethodGet, path, nil)
	if status == http.StatusNotFound {
		return
	}
	if status != http.StatusOK {
		t.Errorf("cleanup precondition read HTTP %d; resource retained", status)
		return
	}
	if createdUID(t, raw) != uid {
		t.Error("cleanup UID no longer matches; resource retained")
		return
	}
	options := encode(t, map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{"uid": uid}})
	_, status = e.request(t, http.MethodDelete, path, options)
	if status != http.StatusOK && status != http.StatusAccepted {
		t.Errorf("UID-precondition cleanup HTTP %d", status)
		return
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, status = e.request(t, http.MethodGet, path, nil)
		if status == http.StatusNotFound {
			t.Log("UID-precondition cleanup confirmed absent for a resource created by this run")
			return
		}
		if time.Now().After(deadline) {
			t.Error("created research resource cleanup remained pending")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func observeTargetNumbers(t *testing.T, stage string, raw []byte, expected []json.RawMessage, generation int64) {
	t.Helper()
	var object struct {
		Metadata struct {
			Generation int64 `json:"generation"`
		} `json:"metadata"`
		Spec struct {
			Values []json.RawMessage `json:"values"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	if object.Metadata.Generation != generation {
		t.Fatalf("%s generation %d; want %d", stage, object.Metadata.Generation, generation)
	}
	if len(object.Spec.Values) != len(expected) {
		t.Fatalf("%s numeric list length changed", stage)
	}
	for i, want := range expected {
		got := object.Spec.Values[i]
		if string(got) != string(want) {
			t.Logf("LIMITATION actual target %s raw input %s -> raw Get %s", stage, want, got)
		} else {
			t.Logf("PRESERVED actual target %s raw number %s", stage, want)
		}
	}
	t.Log(fmt.Sprintf("%s generation %d observed using raw response bytes", stage, generation))
}
