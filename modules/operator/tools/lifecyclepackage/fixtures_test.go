package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

type object map[string]any

const (
	markerPrefix = "paas.mhmirzaei.ir/"
	testImage    = "ghcr.io/example/paas-operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func supportedOptions(version string) Options {
	predecessor := "none"
	if version == "operator-v0.2.1" {
		predecessor = "operator-v0.2.0"
	}
	return Options{
		Version: version, SourceRevision: strings.Repeat("b", 40), Image: testImage,
		Platform: "linux/arm64", KubernetesMinor: "1.37", UpgradeFrom: predecessor,
	}
}

func canonicalInput(t *testing.T) ([]byte, []object) {
	t.Helper()
	data, err := os.ReadFile("testdata/canonical.yaml")
	if err != nil {
		t.Fatal("cannot read synthetic canonical fixture")
	}
	var objects []object
	for _, document := range bytes.Split(data, []byte("\n---\n")) {
		var item object
		if err := yaml.UnmarshalStrict(document, &item); err != nil || item == nil {
			t.Fatal("synthetic canonical fixture must decode as Kubernetes YAML objects")
		}
		objects = append(objects, item)
	}
	return data, objects
}

func encodeJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal("test data cannot encode as JSON")
	}
	return append(data, '\n')
}

func copyObjects(t *testing.T, objects []object) []object {
	t.Helper()
	var result []object
	if err := json.Unmarshal(encodeJSON(t, objects), &result); err != nil {
		t.Fatal("cannot clone synthetic objects")
	}
	return result
}

func inputObjects(t *testing.T, objects []object) []byte {
	t.Helper()
	var input bytes.Buffer
	for i, item := range objects {
		if i > 0 {
			input.WriteString("---\n")
		}
		input.Write(encodeJSON(t, item))
	}
	return input.Bytes()
}

func metadata(item object) map[string]any {
	return item["metadata"].(map[string]any)
}

func findObject(t *testing.T, objects []object, kind, name string) object {
	t.Helper()
	for _, item := range objects {
		if item["kind"] == kind && metadata(item)["name"] == name {
			return item
		}
	}
	t.Fatalf("test fixture lacks %s/%s", kind, name)
	return nil
}

func podTemplate(item object) map[string]any {
	return item["spec"].(map[string]any)["template"].(map[string]any)
}

func firstContainer(item object) map[string]any {
	return podTemplate(item)["spec"].(map[string]any)["containers"].([]any)[0].(map[string]any)
}

func identity(item object) string {
	meta := metadata(item)
	namespace, _ := meta["namespace"].(string)
	return fmt.Sprintf("%s/%s/%s/%s", item["apiVersion"], item["kind"], namespace, meta["name"])
}

type descriptor struct {
	ID         string `json:"id"`
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Stage      string `json:"stage"`
	Origin     string `json:"origin"`
	Condition  string `json:"condition"`
	Retain     bool   `json:"retain"`
}

// Desired descriptors come from the coordinated contract, not Build output.
// The operator ClusterRole identities remain provisional #34 fixture assumptions.
func expectedCatalogue() []descriptor {
	const rbac = "rbac.authorization.k8s.io/v1"
	entries := []descriptor{
		{"application-crd", "apiextensions.k8s.io/v1", "CustomResourceDefinition", "", "applications.paas.mhmirzaei.ir", "runtime", "manifest", "always", true},
		{"bootstrap-account", "v1", "ServiceAccount", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-cluster-role", rbac, "ClusterRole", "", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-cluster-binding", rbac, "ClusterRoleBinding", "", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-role", rbac, "Role", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-binding", rbac, "RoleBinding", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-job", "batch/v1", "Job", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"operator-account", "v1", "ServiceAccount", "paas-system", "operator", "runtime", "manifest", "always", false},
		{"operator-role", rbac, "ClusterRole", "", "operator", "runtime", "manifest", "always", false},
		{"operator-binding", rbac, "ClusterRoleBinding", "", "operator", "runtime", "manifest", "always", false},
		{"operator-service", "v1", "Service", "paas-system", "operator-webhook", "runtime", "manifest", "always", false},
		{"operator-deployment", "apps/v1", "Deployment", "paas-system", "operator", "runtime", "manifest", "always", false},
		{"ingressclass-role", rbac, "ClusterRole", "", "operator-ingress-class", "runtime", "manifest", "traefik-https", false},
		{"ingressclass-binding", rbac, "ClusterRoleBinding", "", "operator-ingress-class", "runtime", "manifest", "traefik-https", false},
		{"admission-secret", "v1", "Secret", "paas-system", "operator-webhook-tls", "bootstrap", "bootstrap", "always", false},
		{"admission-webhook", "admissionregistration.k8s.io/v1", "ValidatingWebhookConfiguration", "", "operator-validating-webhook", "bootstrap", "bootstrap", "always", false},
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries
}

func configuration() map[string]any {
	return map[string]any{
		"networkMode": "traefik-https", "ingressClass": "edge-main",
		"traefikHttpEntrypoint": "web", "traefikHttpsEntrypoint": "websecure",
		"traefikCertificateResolver": "letsencrypt",
	}
}

func specFingerprint(t *testing.T, crd object) string {
	t.Helper()
	// Use the agreed external byte convention, including jq's final newline.
	cmd := exec.Command("jq", "-S", "-c", ".spec")
	cmd.Stdin = bytes.NewReader(encodeJSON(t, crd))
	output, err := cmd.Output()
	if err != nil {
		t.Fatal("test prerequisite: jq must compute the agreed CRD fingerprint")
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(output))
}

func expectedMetadata(t *testing.T, options Options, objects []object) object {
	t.Helper()
	var predecessor any
	if options.UpgradeFrom != "none" {
		predecessor = options.UpgradeFrom
	}
	repository, digest, _ := strings.Cut(options.Image, "@")
	return object{
		"schemaVersion": 1, "component": "operator", "version": options.Version,
		"sourceRevision": options.SourceRevision, "platform": "linux/arm64", "kubernetesMinor": "1.37",
		"scope": "all-namespaces", "namespace": "paas-system", "upgradeFrom": predecessor,
		"image":                    map[string]any{"repository": repository, "manifestDigest": digest},
		"configuration":            configuration(),
		"applicationCRDSpecSHA256": specFingerprint(t, findObject(t, objects, "CustomResourceDefinition", "applications.paas.mhmirzaei.ir")),
		"resources":                expectedCatalogue(),
	}
}

func markers(meta map[string]any, options Options) {
	labels, _ := meta["labels"].(map[string]any)
	if labels == nil {
		labels = map[string]any{}
		meta["labels"] = labels
	}
	labels["app.kubernetes.io/managed-by"] = "paas-engine"
	labels[markerPrefix+"installation-id"] = "INSTALLATION_ID"
	annotations, _ := meta["annotations"].(map[string]any)
	if annotations == nil {
		annotations = map[string]any{}
		meta["annotations"] = annotations
	}
	annotations[markerPrefix+"package-schema"] = "1"
	annotations[markerPrefix+"release-version"] = options.Version
	annotations[markerPrefix+"source-revision"] = options.SourceRevision
}

// A known-good synthetic verifier input, independent of the Build under test.
// This applies only the three explicitly permitted adapter changes to fixtures.
func referenceArtifacts(t *testing.T, options Options) Artifacts {
	t.Helper()
	_, source := canonicalInput(t)
	objects := copyObjects(t, source)
	for _, item := range objects {
		markers(metadata(item), options)
		if item["kind"] != "Deployment" && item["kind"] != "Job" {
			continue
		}
		markers(podTemplate(item)["metadata"].(map[string]any), options)
		container := firstContainer(item)
		container["imagePullPolicy"] = "IfNotPresent"
		if item["kind"] == "Job" {
			env := container["env"].([]any)
			container["env"] = append(env,
				map[string]any{"name": "PAAS_INSTALLATION_ID", "value": "INSTALLATION_ID"},
				map[string]any{"name": "PAAS_PACKAGE_SCHEMA", "value": "1"},
				map[string]any{"name": "PAAS_RELEASE_VERSION", "value": options.Version})
		}
	}
	meta := map[string]any{}
	markers(meta, options)
	result := Artifacts{
		InstallJSON:  encodeJSON(t, object{"apiVersion": "v1", "kind": "List", "metadata": meta, "items": objects}),
		MetadataJSON: encodeJSON(t, expectedMetadata(t, options, source)),
	}
	rechecksum(&result)
	return result
}

func rechecksum(artifacts *Artifacts) {
	artifacts.SHA256SUMS = []byte(fmt.Sprintf("%x  install.json\n%x  metadata.json\n",
		sha256.Sum256(artifacts.InstallJSON), sha256.Sum256(artifacts.MetadataJSON)))
}

func decodeObject(t *testing.T, data []byte) object {
	t.Helper()
	var value object
	if err := json.Unmarshal(data, &value); err != nil || value == nil {
		t.Fatal("artifact must contain exactly one JSON object")
	}
	return value
}

func decodeItems(t *testing.T, artifacts Artifacts) []object {
	t.Helper()
	list := decodeObject(t, artifacts.InstallJSON)
	if list["apiVersion"] != "v1" || list["kind"] != "List" {
		t.Fatal("install.json must be one Kubernetes v1/List")
	}
	items, ok := list["items"].([]any)
	if !ok {
		t.Fatal("install.json must contain an items array")
	}
	result := make([]object, 0, len(items))
	for _, item := range items {
		value, ok := item.(map[string]any)
		if !ok || value["metadata"] == nil {
			t.Fatal("installation items must be Kubernetes objects")
		}
		result = append(result, object(value))
	}
	return result
}

func assertJSONEqual(t *testing.T, actual, expected any, description string) {
	t.Helper()
	var a, b any
	_ = json.Unmarshal(encodeJSON(t, actual), &a)
	_ = json.Unmarshal(encodeJSON(t, expected), &b)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%s differs from the coordinated fixture contract", description)
	}
}

func writeArtifacts(t *testing.T, dir string, artifacts Artifacts) {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal("cannot prepare synthetic package directory")
	}
	for name, data := range map[string][]byte{
		"install.json": artifacts.InstallJSON, "metadata.json": artifacts.MetadataJSON, "SHA256SUMS": artifacts.SHA256SUMS,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal("cannot prepare synthetic package file")
		}
	}
}

// Only jq is available. Record/reject any attempted network, registry, or cluster
// client before it could reach a real target. No credentials are inspected.
func isolateClients(t *testing.T) {
	t.Helper()
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Fatal("test prerequisite: jq must already be installed")
	}
	dir := t.TempDir()
	if err := os.Symlink(jq, filepath.Join(dir, "jq")); err != nil {
		t.Fatal("cannot expose existing jq to isolated test PATH")
	}
	log := filepath.Join(dir, "attempted-clients")
	for _, name := range []string{"kubectl", "curl", "wget", "git", "docker", "helm", "gh"} {
		script := "#!/bin/sh\nprintf '%s\\n' attempted >> \"$LIFECYCLE_TEST_CLIENT_LOG\"\nexit 97\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal("cannot prepare recording client")
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("LIFECYCLE_TEST_CLIENT_LOG", log)
	t.Cleanup(func() {
		if info, err := os.Stat(log); err == nil && info.Size() != 0 {
			t.Error("offline package adapter attempted an external client")
		}
	})
}
