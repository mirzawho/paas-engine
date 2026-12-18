package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Build the future contract from actual checked-in objects, retaining real
// controller rules, CRD schema, admission wiring, and archive provenance.
// This is independent of Prepare so its rejection is observable on the baseline.
func clusterReleaseObjects(t *testing.T) []map[string]any {
	t.Helper()
	var result []map[string]any
	seen := map[string]bool{}
	for _, object := range testInstallObjects(t) {
		meta := objectMap(object["metadata"])
		kind, _ := object["kind"].(string)
		if meta["name"] == "operator" && (kind == "Role" || kind == "RoleBinding" || kind == "ClusterRole" || kind == "ClusterRoleBinding") {
			clusterKind := kind
			if !strings.HasPrefix(kind, "Cluster") {
				clusterKind = "Cluster" + kind
			}
			if seen[clusterKind] {
				continue
			}
			seen[clusterKind] = true
			object["kind"] = clusterKind
			delete(meta, "namespace")
			if strings.HasSuffix(clusterKind, "Binding") {
				objectMap(object["roleRef"])["kind"] = "ClusterRole"
			}
		}
		if kind == "Job" || kind == "Deployment" {
			container := clusterReleaseContainer(object)
			args := container["args"].([]any)
			var selected []any
			for _, raw := range args {
				arg := raw.(string)
				if !strings.HasPrefix(arg, "--namespaces=") && !strings.HasPrefix(arg, "--all-namespaces") {
					selected = append(selected, raw)
				}
			}
			container["args"] = append(selected, "--all-namespaces")
		}
		result = append(result, object)
	}
	return result
}

func clusterReleaseContainer(object map[string]any) map[string]any {
	return objectMap(nested(object, "spec", "template", "spec").(map[string]any)["containers"].([]any)[0])
}

func clusterReleasePackage(t *testing.T) string {
	t.Helper()
	dir := testBasePackage(t)
	writeInstallObjects(t, dir, clusterReleaseObjects(t))
	return dir
}

func assertClusterScopeMetadata(t *testing.T, body []byte) {
	t.Helper()
	meta := testMetadata(t, body)
	if bytes.Contains(body, []byte(testScope)) {
		t.Error("new release metadata still claims the historical three-namespace scope")
	}
	// The contract requires honest scope metadata, not a particular key spelling.
	explicit := false
	for key, value := range meta {
		if strings.Contains(key, "scope") || strings.Contains(key, "namespace") {
			switch value {
			case "all", "*", "all-namespaces", "cluster-wide", "cluster":
				explicit = true
			case "true":
				explicit = explicit || key == "all_namespaces" || key == "all-namespaces"
			}
		}
	}
	if !explicit {
		t.Error("new release metadata does not explicitly identify cluster-wide scope")
	}
}

// TestValidateClusterWideCoordinatedReleaseAssetsWithoutAFixedNamespaceList describes: Validate cluster wide coordinated release assets without a fixed namespace list
//
// Issue #34 AC-1 AC-8 AC-10: release preparation and verification accept the new standard cluster-wide generated package, with explicit all-namespace runtime/bootstrap flags and only exact controller-required runtime ClusterRole privileges; they reject missing mixed restricted or inconsistent scope and excess permissions, preserving existing immutable checksums provenance manual-publication gating. Future standard package metadata records cluster-wide scope rather than falsely naming three target namespaces. Do not publish or alter an existing release; retain strict legacy asset verification where needed and distinguish published operator-v0.1.0 historical scope from newly generated standard scope.
func TestValidateClusterWideCoordinatedReleaseAssetsWithoutAFixedNamespaceList(t *testing.T) {
	t.Run("local manifest validation accepts exact runtime cluster permissions", func(t *testing.T) {
		dir := clusterReleasePackage(t)
		if err := validateInstall(filepath.Join(dir, "install.yaml"), testImage); err != nil {
			t.Fatalf("coordinated all-namespace manifest rejected: %v", err)
		}
	})
	t.Run("prepare verify and immutable assets", func(t *testing.T) {
		dir := clusterReleasePackage(t)
		before := map[string][]byte{}
		for _, name := range testAssets {
			before[name] = readTestFile(t, filepath.Join(dir, name))
		}
		if err := Prepare(dir, testVersion, testSource); err != nil {
			t.Fatalf("new standard cluster-wide package rejected by local preparation: %v", err)
		}
		assertClusterScopeMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
		originalMetadata := testMetadata(t, before["metadata.txt"])
		preparedMetadata := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
		for key, value := range originalMetadata {
			if preparedMetadata[key] != value {
				t.Errorf("cluster-wide preparation changed original metadata %s", key)
			}
		}
		for _, name := range []string{"install.yaml", "operator-image.tar"} {
			if !bytes.Equal(before[name], readTestFile(t, filepath.Join(dir, name))) {
				t.Errorf("preparation rewrote immutable %s", name)
			}
		}
		if err := Verify(dir, testVersion, testSource); err != nil {
			t.Fatalf("prepared cluster-wide package rejected by Verify: %v", err)
		}
		meta := readTestFile(t, filepath.Join(dir, "metadata.txt"))
		sums := readTestFile(t, filepath.Join(dir, "SHA256SUMS"))
		if err := Prepare(dir, testVersion, testSource); err == nil {
			t.Error("cluster-wide package allowed re-preparation of an existing version")
		}
		if !bytes.Equal(meta, readTestFile(t, filepath.Join(dir, "metadata.txt"))) ||
			!bytes.Equal(sums, readTestFile(t, filepath.Join(dir, "SHA256SUMS"))) {
			t.Error("re-preparation rejection changed existing metadata or checksums")
		}
		// A self-consistent hash list must not permit a change of pinned source.
		replaceTestText(t, dir, "metadata.txt", "source_revision="+testSource, "source_revision="+strings.Repeat("a", 40))
		rewriteTestChecksums(t, dir)
		if err := Verify(dir, testVersion, testSource); err == nil {
			t.Error("cluster-wide Verify accepted a rehashed provenance mismatch")
		}
	})
}

func TestRejectInconsistentOrExcessClusterWideReleasePermissions(t *testing.T) {
	for _, defect := range []string{
		"missing runtime cluster role", "missing runtime cluster binding", "runtime namespaced role",
		"missing all flag", "disabled all flag", "mixed scope", "mixed empty scope", "bootstrap restricted scope",
		"wildcard verbs", "wildcard resource", "namespace CRUD", "missing status operation", "extra deployment delete",
		"cluster-admin", "user grant", "extra service account", "wrong operator namespace", "bootstrap bound to runtime",
	} {
		t.Run(defect, func(t *testing.T) {
			objects := clusterReleaseObjects(t)
			var mutated []map[string]any
			applied := false
			for _, object := range objects {
				meta := objectMap(object["metadata"])
				kind := object["kind"]
				if meta["name"] == "operator" && kind == "ClusterRole" {
					rules := object["rules"].([]any)
					switch defect {
					case "missing runtime cluster role":
						applied = true
						continue
					case "runtime namespaced role":
						object["kind"], meta["namespace"] = "Role", "scope-before"
						applied = true
					case "wildcard verbs", "wildcard resource", "namespace CRUD", "extra deployment delete":
						resource, verbs, group := "secrets", []any{"*"}, ""
						switch defect {
						case "wildcard resource":
							resource, verbs = "*", []any{"get"}
						case "namespace CRUD":
							resource, verbs = "namespaces", []any{"get", "list", "create", "update", "delete"}
						case "extra deployment delete":
							group, resource, verbs = "apps", "deployments", []any{"delete"}
						}
						object["rules"] = append(rules, map[string]any{"apiGroups": []any{group}, "resources": []any{resource}, "verbs": verbs})
						applied = true
					case "missing status operation":
						for _, raw := range rules {
							rule := objectMap(raw)
							for _, resource := range rule["resources"].([]any) {
								if resource == "applications/status" {
									rule["verbs"] = []any{"get"}
									applied = true
								}
							}
						}
					}
				}
				if meta["name"] == "operator" && kind == "ClusterRoleBinding" {
					switch defect {
					case "missing runtime cluster binding":
						applied = true
						continue
					case "cluster-admin":
						objectMap(object["roleRef"])["name"] = "cluster-admin"
						applied = true
					case "user grant":
						object["subjects"] = []any{map[string]any{"kind": "User", "name": "synthetic-user", "apiGroup": "rbac.authorization.k8s.io"}}
						applied = true
					case "extra service account":
						object["subjects"] = append(object["subjects"].([]any), map[string]any{"kind": "ServiceAccount", "name": "unrelated", "namespace": "scope-before"})
						applied = true
					case "wrong operator namespace":
						objectMap(object["subjects"].([]any)[0])["namespace"] = "scope-before"
						applied = true
					}
				}
				if meta["name"] == "operator-bootstrap" && kind == "ClusterRoleBinding" && defect == "bootstrap bound to runtime" {
					objectMap(object["subjects"].([]any)[0])["name"] = "operator"
					applied = true
				}
				if (kind == "Deployment" && defect != "bootstrap restricted scope") || (kind == "Job" && defect == "bootstrap restricted scope") {
					container := clusterReleaseContainer(object)
					args := container["args"].([]any)
					switch defect {
					case "missing all flag", "disabled all flag", "bootstrap restricted scope":
						var replacement []any
						for _, arg := range args {
							if arg != "--all-namespaces" {
								replacement = append(replacement, arg)
							}
						}
						if defect == "disabled all flag" {
							replacement = append(replacement, "--all-namespaces=false")
						}
						if defect == "bootstrap restricted scope" {
							replacement = append(replacement, "--namespaces=scope-before")
						}
						container["args"], applied = replacement, true
					case "mixed scope":
						container["args"], applied = append(args, "--namespaces=scope-before"), true
					case "mixed empty scope":
						container["args"], applied = append(args, "--namespaces="), true
					}
				}
				mutated = append(mutated, object)
			}
			if !applied {
				t.Fatal("test mutation did not exercise its target")
			}
			dir := clusterReleasePackage(t)
			writeInstallObjects(t, dir, mutated)
			originalMeta := readTestFile(t, filepath.Join(dir, "metadata.txt"))
			if err := validateInstall(filepath.Join(dir, "install.yaml"), testImage); err == nil {
				t.Error("local manifest validator accepted inconsistent or overprivileged cluster scope")
			}
			if err := Prepare(dir, testVersion, testSource); err == nil {
				t.Error("release preparation accepted inconsistent or overprivileged cluster scope")
			}
			if !bytes.Equal(originalMeta, readTestFile(t, filepath.Join(dir, "metadata.txt"))) {
				t.Error("rejected cluster-wide preparation modified metadata")
			}
			if _, err := os.Stat(filepath.Join(dir, "SHA256SUMS")); !os.IsNotExist(err) {
				t.Error("rejected cluster-wide preparation left publish-ready checksums")
			}
			t.Run("rehashed Verify", func(t *testing.T) {
				prepared := clusterReleasePackage(t)
				if err := Prepare(prepared, testVersion, testSource); err != nil {
					t.Fatalf("valid cluster-wide setup rejected before testing rehashed semantic validation: %v", err)
				}
				writeInstallObjects(t, prepared, mutated)
				rewriteTestChecksums(t, prepared)
				if err := Verify(prepared, testVersion, testSource); err == nil {
					t.Error("Verify accepted hash-consistent but inconsistent or overprivileged cluster-wide package")
				}
			})
		})
	}
}
