package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func routingFixtureObjects(t *testing.T, defect string) []map[string]any {
	t.Helper()
	objects := testInstallObjects(t)
	var container, service map[string]any
	for _, object := range objects {
		if object["kind"] == "Deployment" {
			pod := objectMap(objectMap(objectMap(object["spec"])["template"])["spec"])
			container = objectMap(pod["containers"].([]any)[0])
		}
		if object["kind"] == "Service" {
			service = objectMap(object["spec"])
		}
	}
	if container == nil || service == nil {
		t.Fatal("routing fixture lacks runtime or Service")
	}
	ports := container["ports"].([]any)
	var webhook map[string]any
	for _, raw := range ports {
		if objectMap(raw)["name"] == "webhook" {
			webhook = objectMap(raw)
		}
	}
	servicePort := objectMap(service["ports"].([]any)[0])
	if webhook == nil || webhook["containerPort"] != float64(9443) || webhook["protocol"] != "TCP" || servicePort["targetPort"] != "webhook" {
		t.Fatal("routing fixture no longer matches the checked-in listener and Service")
	}
	switch defect {
	case "missing ports":
		delete(container, "ports")
	case "missing webhook port":
		var keep []any
		for _, raw := range ports {
			if objectMap(raw)["name"] != "webhook" {
				keep = append(keep, raw)
			}
		}
		container["ports"] = keep
	case "renamed webhook port":
		webhook["name"] = "admission"
	case "duplicate webhook port":
		container["ports"] = append(ports, map[string]any{"name": "webhook", "containerPort": 9443, "protocol": "TCP"})
	case "wrong webhook number":
		webhook["containerPort"] = 9444
	case "UDP webhook":
		webhook["protocol"] = "UDP"
	case "SCTP webhook":
		webhook["protocol"] = "SCTP"
	case "Service selects health":
		servicePort["targetPort"] = "health"
	case "Service selects missing name":
		servicePort["targetPort"] = "missing"
	case "Service selects wrong number":
		servicePort["targetPort"] = 9444
	case "wrong Service port":
		servicePort["port"] = 444
	case "UDP Service":
		servicePort["protocol"] = "UDP"
	default:
		t.Fatal("unknown routing mutation")
	}
	return objects
}

func TestRejectBrokenAdmissionPortRouting(t *testing.T) {
	t.Run("valid coordinated routing", func(t *testing.T) {
		dir := testBasePackage(t)
		if err := Prepare(dir, testVersion, testSource); err != nil {
			t.Fatalf("valid listener-to-Service routing rejected: %v", err)
		}
		if err := Verify(dir, testVersion, testSource); err != nil {
			t.Fatalf("valid prepared routing rejected: %v", err)
		}
	})
	for _, defect := range []string{
		"missing ports", "missing webhook port", "renamed webhook port", "duplicate webhook port",
		"wrong webhook number", "UDP webhook", "SCTP webhook", "Service selects health",
		"Service selects missing name", "Service selects wrong number", "wrong Service port", "UDP Service",
	} {
		t.Run(defect, func(t *testing.T) {
			objects := routingFixtureObjects(t, defect)
			t.Run("Prepare", func(t *testing.T) {
				dir := testBasePackage(t)
				writeInstallObjects(t, dir, objects)
				if err := Prepare(dir, testVersion, testSource); err == nil {
					t.Error("Prepare accepted broken admission port routing")
				}
				if _, err := os.Stat(filepath.Join(dir, "SHA256SUMS")); !os.IsNotExist(err) {
					t.Error("broken routing obtained publish-ready checksums")
				}
			})
			t.Run("rehashed Verify", func(t *testing.T) {
				dir := testPreparedPackage(t)
				writeInstallObjects(t, dir, objects)
				rewriteTestChecksums(t, dir)
				if err := Verify(dir, testVersion, testSource); err == nil {
					t.Error("Verify accepted broken admission routing with recomputed checksums")
				}
			})
			t.Run("Publish validates before HTTP", func(t *testing.T) {
				dir := testPreparedPackage(t)
				writeInstallObjects(t, dir, objects)
				rewriteTestChecksums(t, dir)
				requests := 0
				// This case measures local rejection, not tag orchestration. A
				// remote error must not masquerade as successful local validation.
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					w.WriteHeader(http.StatusServiceUnavailable)
				}))
				defer server.Close()
				client := &Client{HTTPClient: server.Client(), APIBaseURL: server.URL, UploadBaseURL: server.URL, Owner: "example", Repository: "operator", Token: testToken}
				if err := client.Publish(context.Background(), dir, testVersion, testSource); err == nil {
					t.Error("Publish accepted broken admission routing")
				}
				if requests != 0 {
					t.Error("broken admission routing reached HTTP instead of failing local verification")
				}
			})
		})
	}
}

func TestPublishAtomicallyPinnedTag(t *testing.T) {
	t.Run("complete source-pinned publication", func(t *testing.T) {
		dir := testPreparedPackage(t)
		server := newGitHubReleaseFixture(t, dir, "")
		if err := server.client().Publish(context.Background(), dir, testVersion, testSource); err != nil {
			t.Fatalf("valid source-pinned publication rejected: %v", err)
		}
		if server.refCreateAttempts != 1 || !server.refCreated || !server.refReadBeforeDraft || !server.refReadAfterAssets || server.refReads < 2 {
			t.Error("publication did not atomically reserve and re-read the exact commit ref before draft creation and after assets")
		}
		if !server.published || server.refSHA != testSource || server.refType != "commit" {
			t.Error("publication did not preserve actual tag identity")
		}
	})
	for _, scenario := range []string{
		"concurrent tag", "ref creation unavailable", "ref creation wrong status", "ref creation invalid JSON",
		"ref creation wrong name", "ref creation wrong SHA", "ref creation wrong type", "ref creation missing object",
		"ref changed before draft", "ref type changed before draft", "ref lookup unavailable before draft",
		"ref changed after assets", "ref type changed after assets", "ref lookup unavailable after assets",
	} {
		t.Run(scenario, func(t *testing.T) {
			dir := testPreparedPackage(t)
			server := newGitHubReleaseFixture(t, dir, scenario)
			err := server.client().Publish(context.Background(), dir, testVersion, testSource)
			if err == nil {
				t.Error("unsafe tag creation or changed/unverifiable actual ref accepted")
			}
			if err != nil && strings.Contains(err.Error(), testToken) {
				t.Error("ref failure leaked credentials")
			}
			if !server.failureInjected {
				t.Error("did not reach the scenario's actual refs API failure or source change")
			}
			if server.published {
				t.Error("ref failure exposed a public release despite original target_commitish response")
			}
			if !strings.Contains(scenario, "after assets") && server.created {
				t.Error("created draft before validating the reserved commit ref")
			}
			if strings.Contains(scenario, "after assets") && (!server.created || len(server.downloaded) != 4) {
				t.Error("did not reach the ref check after asset verification")
			}
		})
	}
	// Preserve the existing collision contract even if the ref is already at
	// exactly the requested commit. No adopting, overwriting, or cleanup.
	t.Run("already present matching commit still rejects", func(t *testing.T) {
		dir := testPreparedPackage(t)
		server := newGitHubReleaseFixture(t, dir, "existing tag")
		if err := server.client().Publish(context.Background(), dir, testVersion, testSource); err == nil {
			t.Error("adopted an existing matching version tag")
		}
		if server.refCreateAttempts != 0 || server.created || server.published {
			t.Error("mutated an existing version")
		}
	})
}

func assertFullSourceFixture(t *testing.T, dir, source string) {
	t.Helper()
	meta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
	if meta["source_revision"] != source || meta["image_reference"] != "paas-engine/operator:"+source {
		t.Fatal("fixture metadata truncated the source")
	}
	install := readTestFile(t, filepath.Join(dir, "install.yaml"))
	if bytes.Count(install, []byte("image: paas-engine/operator:"+source+"\n")) != 2 {
		t.Fatal("fixture workloads do not both use the full source")
	}
	entries := readTestTar(t, readTestFile(t, filepath.Join(dir, "operator-image.tar")))
	var manifest []struct {
		Config           string
		RepoTags, Layers []string
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil || len(manifest) != 1 {
		t.Fatal("invalid full-source Docker-save manifest")
	}
	image := manifest[0]
	configBytes := entries[image.Config]
	if !reflect.DeepEqual(image.RepoTags, []string{"paas-engine/operator:" + source}) || meta["image_id"] != "sha256:"+testDigest(configBytes) || image.Config != testDigest(configBytes)+".json" {
		t.Fatal("full-source config digest/image ID/reference are inconsistent")
	}
	var config struct {
		OS, Architecture string
		Config           struct{ Labels map[string]string }
		RootFS           struct {
			DiffIDs []string `json:"diff_ids"`
		}
	}
	if err := json.Unmarshal(configBytes, &config); err != nil {
		t.Fatal("invalid full-source config JSON")
	}
	if config.Config.Labels["org.opencontainers.image.revision"] != source || config.OS != "linux" || config.Architecture != "arm64" || len(image.Layers) != 1 || len(config.RootFS.DiffIDs) != 1 {
		t.Fatal("full-source archive config identity is inconsistent")
	}
	layer := entries[image.Layers[0]]
	if config.RootFS.DiffIDs[0] != "sha256:"+testDigest(layer) || len(readTestTar(t, layer)["operator"]) == 0 {
		t.Fatal("full-source image layer is not real or digest-consistent")
	}
}

func TestPreserveFullGitSourceRevision(t *testing.T) {
	for _, source := range []string{testSource, testSource64} {
		name := "40 hex"
		if len(source) == 64 {
			name = "64 hex"
		}
		t.Run(name, func(t *testing.T) {
			t.Run("Prepare", func(t *testing.T) {
				dir := testBasePackageForSource(t, source)
				assertFullSourceFixture(t, dir, source)
				if err := Prepare(dir, testVersion, source); err != nil {
					t.Fatalf("full native source revision rejected by Prepare: %v", err)
				}
				meta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
				if meta["source_revision"] != source {
					t.Error("Prepare truncated the native source revision")
				}
				if err := Verify(dir, testVersion, source); err != nil {
					t.Fatalf("prepared full-source package rejected: %v", err)
				}
			})
			t.Run("Verify independently prepared bytes", func(t *testing.T) {
				dir := testPreparedPackageForSource(t, source)
				assertFullSourceFixture(t, dir, source)
				if err := Verify(dir, testVersion, source); err != nil {
					t.Fatalf("full native source revision rejected by Verify: %v", err)
				}
			})
			t.Run("Publish preserves full ref and release source", func(t *testing.T) {
				dir := testPreparedPackageForSource(t, source)
				server := newGitHubReleaseFixture(t, dir, "")
				if err := server.client().Publish(context.Background(), dir, testVersion, source); err != nil {
					t.Fatalf("full native source revision rejected by Publish: %v", err)
				}
				if server.refCreateAttempts != 1 || server.refSHA != source || !server.refReadBeforeDraft || !server.refReadAfterAssets || !server.published {
					t.Error("publication did not preserve all source characters through refs and release requests")
				}
			})
		})
	}
	for _, source := range []string{
		strings.Repeat("a", 39), strings.Repeat("a", 41), strings.Repeat("a", 63), strings.Repeat("a", 65),
		strings.Repeat("A", 40), strings.Repeat("A", 64), strings.Repeat("g", 40), strings.Repeat("g", 64),
	} {
		t.Run("invalid "+source, func(t *testing.T) {
			// Keep the package coherent so rejection measures ID validity rather
			// than an unrelated metadata/archive mismatch.
			base := testBasePackageForSource(t, source)
			if err := Prepare(base, testVersion, source); err == nil {
				t.Error("unsupported-length, uppercase, or nonhex source accepted by Prepare")
			}
			if _, err := os.Stat(filepath.Join(base, "SHA256SUMS")); !os.IsNotExist(err) {
				t.Error("invalid source obtained checksums")
			}
			prepared := testPreparedPackageForSource(t, source)
			if err := Verify(prepared, testVersion, source); err == nil {
				t.Error("invalid native source accepted by Verify")
			}
			server := newGitHubReleaseFixture(t, prepared, "")
			if err := server.client().Publish(context.Background(), prepared, testVersion, source); err == nil {
				t.Error("invalid source accepted by Publish")
			}
			if len(server.requests) != 0 {
				t.Error("invalid source reached remote API")
			}
		})
	}
	t.Run("64 character source cannot be truncated to valid SHA1 length", func(t *testing.T) {
		dir := testPreparedPackageForSource(t, testSource64)
		short := testSource64[:40]
		if short != testSource {
			t.Fatal("fixture must expose the common-prefix truncation boundary")
		}
		if err := Verify(dir, testVersion, short); err == nil {
			t.Error("Verify adopted a truncated source identity")
		}
		server := newGitHubReleaseFixture(t, dir, "")
		if err := server.client().Publish(context.Background(), dir, testVersion, short); err == nil {
			t.Error("Publish adopted a truncated source identity")
		}
		if len(server.requests) != 0 {
			t.Error("truncated source reached remote API")
		}
	})
}

func TestReleaseSourceAndReferenceFixtures(t *testing.T) {
	if len(testSource64) != 64 || len(testSource) != 40 {
		t.Fatal("fixture source lengths are incorrect")
	}
	for _, source := range []string{testSource, testSource64} {
		assertFullSourceFixture(t, testPreparedPackageForSource(t, source), source)
	}
	for _, scenario := range []string{"", "concurrent tag", "ref changed before draft"} {
		t.Run("real refs API fixture "+scenario, func(t *testing.T) {
			server := newGitHubReleaseFixture(t, testPreparedPackageForSource(t, testSource64), scenario)
			call := func(method, path string, body any, status int) map[string]any {
				t.Helper()
				var input io.Reader
				if raw, ok := body.([]byte); ok {
					input = bytes.NewReader(raw)
				} else if body != nil {
					input = bytes.NewReader(testJSON(t, body))
				}
				request, err := http.NewRequest(method, server.server.URL+testAPIRepo+path, input)
				if err != nil {
					t.Fatal("fixture request construction failed")
				}
				request.Header.Set("Authorization", "Bearer "+testToken)
				if method == http.MethodPost && strings.Contains(path, "/assets?") {
					request.Header.Set("Content-Type", "application/octet-stream")
				}
				if method == http.MethodGet && strings.HasPrefix(path, "/releases/assets/") {
					request.Header.Set("Accept", "application/octet-stream")
				}
				response, err := server.server.Client().Do(request)
				if err != nil {
					t.Fatal("fixture HTTP request failed")
				}
				defer response.Body.Close()
				if response.StatusCode != status {
					t.Fatalf("fixture returned HTTP %d, want %d", response.StatusCode, status)
				}
				if response.Header.Get("Content-Type") == "application/octet-stream" {
					data, err := io.ReadAll(response.Body)
					if err != nil {
						t.Fatal("fixture binary response failed")
					}
					return map[string]any{"bytes": data}
				}
				var value any
				if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
					t.Fatal("fixture JSON response failed")
				}
				return objectMap(value)
			}
			call(http.MethodGet, "/releases", nil, http.StatusOK)
			call(http.MethodGet, "/releases/tags/"+testVersion, nil, http.StatusNotFound)
			call(http.MethodGet, "/git/ref/tags/"+testVersion, nil, http.StatusNotFound)
			wantStatus := http.StatusCreated
			if scenario == "concurrent tag" {
				wantStatus = http.StatusUnprocessableEntity
			}
			created := call(http.MethodPost, "/git/refs", map[string]string{"ref": "refs/tags/" + testVersion, "sha": testSource64}, wantStatus)
			if scenario == "concurrent tag" {
				if !server.failureInjected || server.refCreated {
					t.Error("fixture failed to model the atomic-create race")
				}
				return
			}
			if objectMap(created["object"])["sha"] != testSource64 {
				t.Fatal("fixture create response did not preserve full source")
			}
			actual := call(http.MethodGet, "/git/ref/tags/"+testVersion, nil, http.StatusOK)
			wantSHA := testSource64
			if scenario == "ref changed before draft" {
				wantSHA = strings.Repeat("f", 64)
			}
			if objectMap(actual["object"])["sha"] != wantSHA || server.release()["target_commitish"] != testSource64 {
				t.Error("fixture conflates actual tag identity and release target_commitish")
			}
			if scenario != "" {
				return
			}
			// This checks the fixture's successful HTTP path, not the production
			// Client.Publish orchestration (which is exercised by regression tests).
			call(http.MethodPost, "/releases", map[string]any{"draft": true, "tag_name": testVersion, "target_commitish": testSource64}, http.StatusCreated)
			for _, name := range append(append([]string{}, testAssets...), "SHA256SUMS") {
				asset := call(http.MethodPost, "/releases/7/assets?name="+name, server.files[name], http.StatusCreated)
				path := fmt.Sprintf("/releases/assets/%.0f", asset["id"])
				download := call(http.MethodGet, path, nil, http.StatusOK)
				if !bytes.Equal(download["bytes"].([]byte), server.files[name]) {
					t.Fatal("fixture did not return exact asset bytes")
				}
			}
			call(http.MethodGet, "/git/ref/tags/"+testVersion, nil, http.StatusOK)
			call(http.MethodPatch, "/releases/7", map[string]any{"draft": false}, http.StatusOK)
			if !server.published {
				t.Error("fixture rejects a complete correctly pinned HTTP sequence")
			}
		})
	}
}
