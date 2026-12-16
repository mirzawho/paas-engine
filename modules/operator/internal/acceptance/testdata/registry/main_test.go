package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestIsolateRegistryFixtureImageIdentityFromThePreloadedRuntime describes: Isolate registry fixture image identity from the preloaded runtime
//
// Loading a single runtime Docker-save archive for the synthetic outage registry must produce a distinct image config digest, preserving OS architecture User Entrypoint Env rootfs and layer bytes and existing labels. Add only a deterministic fixture metadata label; source archive remains unchanged. This prevents a kubelet registry-pull record from sharing the preloaded fixture image ID and requiring credentials for its unavailable original repository. Do not change kubelet policy or records.
func TestIsolateRegistryFixtureImageIdentityFromThePreloadedRuntime(t *testing.T) {
	checksum := func(raw []byte) string {
		sum := sha256.Sum256(raw)
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	plainLayer := []byte("synthetic uncompressed layer")
	var compressedLayer bytes.Buffer
	compressor := gzip.NewWriter(&compressedLayer)
	if _, err := compressor.Write([]byte("second synthetic layer")); err != nil {
		t.Fatal(err)
	}
	if err := compressor.Close(); err != nil {
		t.Fatal(err)
	}
	config := []byte(`{"architecture":"arm64","os":"linux","created":"2026-01-01T00:00:00Z","config":{"User":"65532:65532","Entrypoint":["/runtime"],"Cmd":["serve"],"Env":["MODE=http","PATH=/bin"],"WorkingDir":"/","Labels":{"fixture.example.test/preserved":"original","fixture.example.test/empty":""}},"rootfs":{"type":"layers","diff_ids":["sha256:synthetic-first","sha256:synthetic-second"]},"history":[{"created_by":"synthetic fixture","empty_layer":false}],"unknown":{"integer":9007199254740993,"nested":[true,null,"retain"]}}`)
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for _, entry := range []struct {
		name string
		raw  []byte
	}{
		{"manifest.json", []byte(`[{"Config":"config.json","RepoTags":["synthetic/runtime:original"],"Layers":["first/layer.tar","second/layer.tar.gz"]}]`)},
		{"config.json", config},
		{"first/layer.tar", plainLayer},
		{"second/layer.tar.gz", compressedLayer.Bytes()},
	} {
		if err := writer.WriteHeader(&tar.Header{Name: entry.name, Mode: 0o600, Size: int64(len(entry.raw))}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(entry.raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "runtime.tar")
	if err := os.WriteFile(name, archive.Bytes(), 0o600); err != nil {
		t.Fatal("synthetic archive setup failed")
	}
	loaded, err := loadArchive(name)
	if err != nil {
		t.Fatal("loading the valid synthetic Docker-save archive failed")
	}
	var manifest struct {
		Config struct {
			Digest string `json:"digest"`
			Size   int    `json:"size"`
		} `json:"config"`
		Layers []struct {
			Digest    string `json:"digest"`
			Size      int    `json:"size"`
			MediaType string `json:"mediaType"`
		} `json:"layers"`
	}
	if err := json.Unmarshal(loaded.manifest, &manifest); err != nil {
		t.Fatal("served manifest is invalid JSON")
	}
	if manifest.Config.Digest == checksum(config) {
		t.Error("registry fixture reused the preloaded runtime config identity; want a distinct image config digest")
	}
	servedConfig, exists := loaded.blobs[manifest.Config.Digest]
	if !exists || checksum(servedConfig) != manifest.Config.Digest || len(servedConfig) != manifest.Config.Size {
		t.Fatal("served config descriptor does not identify its exact blob")
	}
	decode := func(raw []byte) map[string]any {
		t.Helper()
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value map[string]any
		if decoder.Decode(&value) != nil {
			t.Fatal("image config is invalid JSON")
		}
		return value
	}
	original, served := decode(config), decode(servedConfig)
	originalSettings := original["config"].(map[string]any)
	servedSettings, ok := served["config"].(map[string]any)
	if !ok {
		t.Fatal("served image lost its container config")
	}
	originalLabels := originalSettings["Labels"].(map[string]any)
	servedLabels, ok := servedSettings["Labels"].(map[string]any)
	if !ok {
		t.Fatal("served image lost its existing labels")
	}
	added := 0
	for key, value := range servedLabels {
		if _, exists := originalLabels[key]; !exists {
			text, isString := value.(string)
			if key == "" || !isString || text == "" {
				t.Error("fixture isolation label must have a nonempty key and value")
			}
			added++
			delete(servedLabels, key)
		}
	}
	if added != 1 {
		t.Errorf("added isolation labels=%d; want exactly one deterministic test-only label", added)
	}
	if !reflect.DeepEqual(original, served) {
		t.Error("image config fields or existing labels changed beyond the single fixture label")
	}
	layers := [][]byte{plainLayer, compressedLayer.Bytes()}
	if len(manifest.Layers) != len(layers) {
		t.Fatal("image layer count changed")
	}
	for index, expected := range layers {
		layer := manifest.Layers[index]
		media := "application/vnd.oci.image.layer.v1.tar"
		if index == 1 {
			media += "+gzip"
		}
		if layer.Digest != checksum(expected) || layer.Size != len(expected) || layer.MediaType != media || !bytes.Equal(loaded.blobs[layer.Digest], expected) {
			t.Errorf("layer %d bytes or descriptor changed", index)
		}
	}
	repeated, err := loadArchive(name)
	if err != nil || repeated == nil || !bytes.Equal(loaded.manifest, repeated.manifest) || !reflect.DeepEqual(loaded.blobs, repeated.blobs) {
		t.Error("repeated archive loads must produce deterministic manifest and config identity")
	}
	after, err := os.ReadFile(name)
	if err != nil || !bytes.Equal(after, archive.Bytes()) {
		t.Error("loading the registry fixture modified the source archive")
	}
}
