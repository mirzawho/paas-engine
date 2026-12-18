package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

const (
	testVersion  = "operator-v1.2.3"
	testSource   = "0123456789abcdef0123456789abcdef01234567"
	testSource64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testImage    = "paas-engine/operator:" + testSource
	testScope    = "phase1-acceptance,phase1-secondary,operator-example"
)

var testAssets = []string{"install.yaml", "operator-image.tar", "metadata.txt"}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("could not read test input:", filepath.Base(path))
	}
	return data
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal("could not write test fixture:", filepath.Base(path))
	}
}

func testDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func testJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal("could not marshal fixture")
	}
	return data
}

func testTar(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := tar.NewWriter(&buf)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := entries[name]
		if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readTestTar(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	result := map[string][]byte{}
	reader := tar.NewReader(bytes.NewReader(data))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return result
		}
		if err != nil {
			t.Fatal("invalid test archive:", err)
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		result[header.Name] = body
	}
}

// This is the legacy Docker-save layout emitted by docker image save, not an
// arbitrary tar with an image-looking filename. The inner layer is a real tar;
// its uncompressed digest is the config's rootfs.diff_ids entry.
func testDockerArchive(t *testing.T) ([]byte, string) {
	t.Helper()
	return testDockerArchiveForSource(t, testSource)
}

func testDockerArchiveForSource(t *testing.T, source string) ([]byte, string) {
	t.Helper()
	layer := testTar(t, map[string][]byte{"operator": []byte("synthetic executable fixture\n")})
	layerID := testDigest(layer)
	config := testJSON(t, map[string]any{
		"architecture": "arm64", "os": "linux",
		"config": map[string]any{
			"User": "65532:65532", "Entrypoint": []string{"/operator"},
			"Labels": map[string]string{"org.opencontainers.image.revision": source},
		},
		"rootfs":  map[string]any{"type": "layers", "diff_ids": []string{"sha256:" + layerID}},
		"history": []map[string]any{{"created_by": "COPY operator /operator"}},
	})
	configID := testDigest(config)
	manifest := []map[string]any{{
		"Config": configID + ".json", "RepoTags": []string{"paas-engine/operator:" + source},
		"Layers": []string{layerID + "/layer.tar"},
	}}
	return testTar(t, map[string][]byte{
		"manifest.json":        testJSON(t, manifest),
		configID + ".json":     config,
		layerID + "/layer.tar": layer,
		layerID + "/VERSION":   []byte("1.0"),
		layerID + "/json":      testJSON(t, map[string]string{"id": layerID}),
		"repositories":         testJSON(t, map[string]any{"paas-engine/operator": map[string]string{source: layerID}}),
	}), "sha256:" + configID
}

func objectMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

// Read actual config resources and apply only the renderer's documented
// transformations (stage labels, workload settings, and per-namespace RBAC).
// These fixtures intentionally preserve the legacy restricted package contract;
// cluster_scope_test.go derives the new standard contract separately.
// No kustomize, Docker process, cluster, or network is needed.
func testInstallObjects(t *testing.T) []map[string]any {
	t.Helper()
	var result []map[string]any
	for _, input := range []struct{ path, stage string }{
		{"crd/bases/paas.mhmirzaei.ir_applications.yaml", "runtime"},
		{"bootstrap/service_account.yaml", "bootstrap"},
		{"bootstrap/cluster_role.yaml", "bootstrap"},
		{"bootstrap/cluster_role_binding.yaml", "bootstrap"},
		{"bootstrap/role.yaml", "bootstrap"},
		{"bootstrap/role_binding.yaml", "bootstrap"},
		{"bootstrap/job.yaml", "bootstrap"},
		{"manager/service_account.yaml", "runtime"},
		{"manager/service.yaml", "runtime"},
		{"manager/deployment.yaml", "runtime"},
		// Frozen from the v0.1.0 source Role so future runtime RBAC changes do
		// not rewrite the historical release fixture.
		{"testdata/operator-v0.1.0-role.yaml", "runtime"},
		{"rbac/role_binding.yaml", "runtime"},
	} {
		path := "../../config/" + input.path
		if strings.HasPrefix(input.path, "testdata/") {
			path = input.path
		}
		var object map[string]any
		if err := yaml.Unmarshal(readTestFile(t, path), &object); err != nil {
			t.Fatal("invalid checked-in config fixture")
		}
		meta := objectMap(object["metadata"])
		labels := objectMap(meta["labels"])
		if labels == nil {
			labels = map[string]any{}
			meta["labels"] = labels
		}
		labels["paas.mhmirzaei.ir/install-stage"] = input.stage
		if object["kind"] == "Job" || object["kind"] == "Deployment" {
			pod := objectMap(objectMap(objectMap(object["spec"])["template"])["spec"])
			container := objectMap(pod["containers"].([]any)[0])
			container["image"], container["imagePullPolicy"] = testImage, "Never"
			args := container["args"].([]any)
			var restricted []any
			for _, value := range args {
				arg := value.(string)
				if !strings.HasPrefix(arg, "--namespaces=") && !strings.HasPrefix(arg, "--all-namespaces") {
					restricted = append(restricted, value)
				}
			}
			container["args"] = append(restricted, "--namespaces="+testScope)
		}
		if (object["kind"] == "Role" || object["kind"] == "RoleBinding" || object["kind"] == "ClusterRole" || object["kind"] == "ClusterRoleBinding") && meta["name"] == "operator" {
			if object["kind"] == "ClusterRole" {
				object["kind"] = "Role"
			}
			if object["kind"] == "ClusterRoleBinding" {
				object["kind"] = "RoleBinding"
				objectMap(object["roleRef"])["kind"] = "Role"
			}
			for _, namespace := range strings.Split(testScope, ",") {
				var clone map[string]any
				if err := json.Unmarshal(testJSON(t, object), &clone); err != nil {
					t.Fatal(err)
				}
				objectMap(clone["metadata"])["namespace"] = namespace
				result = append(result, clone)
			}
		} else {
			result = append(result, object)
		}
	}
	return result
}

func writeInstallObjects(t *testing.T, dir string, objects []map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	for _, object := range objects {
		data, err := yaml.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
		buf.WriteString("---\n")
		buf.Write(data)
	}
	writeTestFile(t, filepath.Join(dir, "install.yaml"), buf.Bytes())
}

func testBasePackage(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeInstallObjects(t, dir, testInstallObjects(t))
	archive, imageID := testDockerArchive(t)
	writeTestFile(t, filepath.Join(dir, "operator-image.tar"), archive)
	// Keep the builder/tool fields produced by Makefile package.
	metadata := fmt.Sprintf("source_revision=%s\nimage_reference=%s\nimage_id=%s\nplatform=linux/arm64\nbuildx=v0.30.0\ngo=1.27.3\ncontroller_gen=v0.23.0\nsetup_envtest=v0.25.3\nenvtest_kubernetes=1.37.0\nkustomize=v5.8.3\nbuilder=golang:1.27.3@sha256:e519d3b0a5b285e5aa53ab9eef02bc6bbb9cb04608389b743a136a9ce75f0d1e\n", testSource, testImage, imageID)
	writeTestFile(t, filepath.Join(dir, "metadata.txt"), []byte(metadata))
	return dir
}

// Change the source coherently, including the config digest/image ID. This must
// not be a text replacement inside a tar with a now-invalid config filename.
func testBasePackageForSource(t *testing.T, source string) string {
	t.Helper()
	dir := testBasePackage(t)
	if source == testSource {
		return dir
	}
	replaceTestText(t, dir, "install.yaml", testImage, "paas-engine/operator:"+source)
	path := filepath.Join(dir, "metadata.txt")
	before := readTestFile(t, path)
	oldID := testMetadata(t, before)["image_id"]
	archive, imageID := testDockerArchiveForSource(t, source)
	writeTestFile(t, filepath.Join(dir, "operator-image.tar"), archive)
	metadata := bytes.ReplaceAll(before, []byte(testSource), []byte(source))
	metadata = bytes.ReplaceAll(metadata, []byte(oldID), []byte(imageID))
	writeTestFile(t, path, metadata)
	return dir
}

func rewriteTestChecksums(t *testing.T, dir string) []byte {
	t.Helper()
	var result strings.Builder
	for _, name := range testAssets {
		fmt.Fprintf(&result, "%s  %s\n", testDigest(readTestFile(t, filepath.Join(dir, name))), name)
	}
	writeTestFile(t, filepath.Join(dir, "SHA256SUMS"), []byte(result.String()))
	return []byte(result.String())
}

// Do not use Prepare as setup: Verify and Publish must reach their own behavior
// even while Prepare is still a stub.
func testPreparedPackage(t *testing.T) string {
	t.Helper()
	return testPreparedPackageForSource(t, testSource)
}

func testPreparedPackageForSource(t *testing.T, source string) string {
	t.Helper()
	dir := testBasePackageForSource(t, source)
	path := filepath.Join(dir, "metadata.txt")
	metadata := append(readTestFile(t, path), []byte("release_version="+testVersion+"\ntarget_namespaces="+testScope+"\ningress_class=traefik\n")...)
	writeTestFile(t, path, metadata)
	rewriteTestChecksums(t, dir)
	return dir
}

func replaceTestText(t *testing.T, dir, file, old, replacement string) {
	t.Helper()
	path := filepath.Join(dir, file)
	body := readTestFile(t, path)
	if !bytes.Contains(body, []byte(old)) {
		t.Fatal("fixture mutation did not match")
	}
	writeTestFile(t, path, bytes.ReplaceAll(body, []byte(old), []byte(replacement)))
}

func mutateTestArchive(t *testing.T, dir string, mutate func(map[string][]byte)) {
	t.Helper()
	path := filepath.Join(dir, "operator-image.tar")
	entries := readTestTar(t, readTestFile(t, path))
	mutate(entries)
	writeTestFile(t, path, testTar(t, entries))
}

func testMetadata(t *testing.T, data []byte) map[string]string {
	t.Helper()
	result := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || value == "" {
			t.Fatal("metadata must contain nonempty key=value records")
		}
		if _, exists := result[key]; exists {
			t.Fatal("metadata contains duplicate keys:", key)
		}
		result[key] = value
	}
	return result
}

func TestReleaseFixturesAreCoordinated(t *testing.T) {
	dir := testPreparedPackage(t)
	meta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
	entries := readTestTar(t, readTestFile(t, filepath.Join(dir, "operator-image.tar")))
	var manifest []struct {
		Config           string
		RepoTags, Layers []string
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil || len(manifest) != 1 {
		t.Fatal("fixture must have exactly one saved image")
	}
	image := manifest[0]
	if !reflect.DeepEqual(image.RepoTags, []string{testImage}) || meta["image_id"] != "sha256:"+testDigest(entries[image.Config]) {
		t.Fatal("fixture archive identity is inconsistent")
	}
	var config struct {
		Architecture, OS string
		Config           struct{ Labels map[string]string }
		RootFS           struct {
			DiffIDs []string `json:"diff_ids"`
		}
	}
	if err := json.Unmarshal(entries[image.Config], &config); err != nil {
		t.Fatal(err)
	}
	if config.OS != "linux" || config.Architecture != "arm64" || config.Config.Labels["org.opencontainers.image.revision"] != testSource || len(config.RootFS.DiffIDs) != 1 || len(image.Layers) != 1 {
		t.Fatal("fixture config is inconsistent")
	}
	layer := entries[image.Layers[0]]
	if config.RootFS.DiffIDs[0] != "sha256:"+testDigest(layer) || len(readTestTar(t, layer)["operator"]) == 0 {
		t.Fatal("fixture layer must be real, nonempty, and digest-consistent")
	}
	objects := testInstallObjects(t)
	if len(objects) != 16 {
		t.Fatalf("expected 16 coordinated resources, got %d", len(objects))
	}
	roles, bindings, workloads := 0, 0, 0
	for _, object := range objects {
		meta := objectMap(object["metadata"])
		if object["kind"] == "Namespace" || object["kind"] == "Secret" {
			t.Fatal("fixture must not contain emitted Namespace/Secret")
		}
		if meta["name"] == "operator" && object["kind"] == "Role" {
			roles++
		}
		if meta["name"] == "operator" && object["kind"] == "RoleBinding" {
			bindings++
		}
		if object["kind"] == "Job" || object["kind"] == "Deployment" {
			workloads++
			pod := objectMap(objectMap(objectMap(object["spec"])["template"])["spec"])
			container := objectMap(pod["containers"].([]any)[0])
			if container["image"] != testImage || container["imagePullPolicy"] != "Never" || !strings.Contains(fmt.Sprint(container["args"]), "--namespaces="+testScope) {
				t.Fatal("fixture workload does not match package")
			}
		}
	}
	if roles != 3 || bindings != 3 || workloads != 2 {
		t.Fatal("fixture lacks coordinated runtime scope or bootstrap/runtime workloads")
	}
}
