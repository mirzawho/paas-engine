package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrepareCoordinatedReleaseAssets(t *testing.T) {
	dir := testBasePackage(t)
	manifest := readTestFile(t, filepath.Join(dir, "install.yaml"))
	archive := readTestFile(t, filepath.Join(dir, "operator-image.tar"))
	originalMeta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
	if err := Prepare(dir, testVersion, testSource); err != nil {
		t.Fatalf("valid coordinated package rejected: %v", err)
	}
	if !bytes.Equal(manifest, readTestFile(t, filepath.Join(dir, "install.yaml"))) ||
		!bytes.Equal(archive, readTestFile(t, filepath.Join(dir, "operator-image.tar"))) {
		t.Error("preparation changed the manifest or saved image identity")
	}
	meta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
	for key, value := range originalMeta {
		if meta[key] != value {
			t.Errorf("preparation lost original metadata field %s", key)
		}
	}
	for key, want := range map[string]string{
		"release_version": testVersion, "source_revision": testSource,
		"image_reference": testImage, "platform": "linux/arm64",
		"target_namespaces": testScope, "ingress_class": "traefik",
	} {
		if meta[key] != want {
			t.Errorf("metadata %s = %q, want %q", key, meta[key], want)
		}
	}
	var expected strings.Builder
	for _, name := range testAssets {
		expected.WriteString(testDigest(readTestFile(t, filepath.Join(dir, name))) + "  " + name + "\n")
	}
	sums := readTestFile(t, filepath.Join(dir, "SHA256SUMS"))
	if string(sums) != expected.String() {
		t.Error("SHA256SUMS is not the exact deterministic three-basename list")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !reflect.DeepEqual(names, []string{"SHA256SUMS", "install.yaml", "metadata.txt", "operator-image.tar"}) {
		t.Error("prepared output contains missing or unexpected entries")
	}
	if err := Verify(dir, testVersion, testSource); err != nil {
		t.Errorf("Prepare produced a package Verify rejects: %v", err)
	}
	preparedMeta := readTestFile(t, filepath.Join(dir, "metadata.txt"))
	if err := Prepare(dir, testVersion, testSource); err == nil {
		t.Error("silently re-prepared an existing version")
	}
	if !bytes.Equal(preparedMeta, readTestFile(t, filepath.Join(dir, "metadata.txt"))) ||
		!bytes.Equal(sums, readTestFile(t, filepath.Join(dir, "SHA256SUMS"))) {
		t.Error("rejected re-prepare overwrote existing output")
	}
	t.Run("deterministic preparation", func(t *testing.T) {
		second := testBasePackage(t)
		if err := Prepare(second, testVersion, testSource); err != nil {
			t.Fatal(err)
		}
		for _, name := range append(append([]string{}, testAssets...), "SHA256SUMS") {
			if !bytes.Equal(readTestFile(t, filepath.Join(dir, name)), readTestFile(t, filepath.Join(second, name))) {
				t.Errorf("identical package produced different %s", name)
			}
		}
	})
}

type invalidReleaseCase struct {
	name   string
	mutate func(*testing.T, string)
}

func invalidReleaseCases() []invalidReleaseCase {
	var cases []invalidReleaseCase
	for _, asset := range testAssets {
		cases = append(cases,
			invalidReleaseCase{"missing " + asset, func(t *testing.T, dir string) {
				if err := os.Remove(filepath.Join(dir, asset)); err != nil {
					t.Fatal(err)
				}
			}},
			invalidReleaseCase{"empty " + asset, func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, asset), nil)
			}},
			invalidReleaseCase{"directory " + asset, func(t *testing.T, dir string) {
				if err := os.Remove(filepath.Join(dir, asset)); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(dir, asset), 0700); err != nil {
					t.Fatal(err)
				}
			}},
			invalidReleaseCase{"symlink " + asset, func(t *testing.T, dir string) {
				body := readTestFile(t, filepath.Join(dir, asset))
				target := filepath.Join(t.TempDir(), "target")
				writeTestFile(t, target, body)
				if err := os.Remove(filepath.Join(dir, asset)); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(dir, asset)); err != nil {
					t.Fatal(err)
				}
			}},
		)
	}
	for _, change := range []struct{ name, old, replacement string }{
		{"metadata source mismatch", testSource, strings.Repeat("a", 40)},
		{"metadata image mismatch", testImage, "paas-engine/operator:other"},
		{"metadata image ID mismatch", "image_id=sha256:", "image_id=sha512:"},
		{"metadata platform mismatch", "platform=linux/arm64", "platform=linux/amd64"},
		{"duplicate metadata key", "platform=linux/arm64\n", "platform=linux/arm64\nplatform=linux/arm64\n"},
		{"conflicting metadata key", "platform=linux/arm64\n", "platform=linux/arm64\nplatform=linux/amd64\n"},
		{"malformed metadata", "platform=linux/arm64", "platform linux/arm64"},
		{"missing metadata identity", "image_reference=" + testImage + "\n", ""},
	} {
		cases = append(cases, invalidReleaseCase{change.name, func(t *testing.T, dir string) {
			replaceTestText(t, dir, "metadata.txt", change.old, change.replacement)
		}})
	}
	cases = append(cases,
		invalidReleaseCase{"extra publishable file", func(t *testing.T, dir string) {
			writeTestFile(t, filepath.Join(dir, "unrelated.txt"), []byte("not a release asset"))
		}},
		invalidReleaseCase{"invalid YAML", func(t *testing.T, dir string) {
			writeTestFile(t, filepath.Join(dir, "install.yaml"), []byte("spec: [\n"))
		}},
		invalidReleaseCase{"empty image archive", func(t *testing.T, dir string) {
			writeTestFile(t, filepath.Join(dir, "operator-image.tar"), testTar(t, nil))
		}},
		invalidReleaseCase{"nonarchive image", func(t *testing.T, dir string) {
			writeTestFile(t, filepath.Join(dir, "operator-image.tar"), []byte("not a Docker-save tar"))
		}},
	)
	for _, kind := range []string{"Job", "Deployment", "CustomResourceDefinition", "ServiceAccount", "Service", "ClusterRole", "ClusterRoleBinding", "Role", "RoleBinding"} {
		cases = append(cases, invalidReleaseCase{"missing " + kind + " resource", func(t *testing.T, dir string) {
			objects := testInstallObjects(t)
			for i, object := range objects {
				if object["kind"] == kind {
					writeInstallObjects(t, dir, append(objects[:i], objects[i+1:]...))
					return
				}
			}
			t.Fatal("fixture kind not found")
		}})
	}
	for _, namespace := range strings.Split(testScope, ",") {
		for _, kind := range []string{"Role", "RoleBinding"} {
			cases = append(cases, invalidReleaseCase{"missing runtime " + kind + " in " + namespace, func(t *testing.T, dir string) {
				objects := testInstallObjects(t)
				for i, object := range objects {
					meta := objectMap(object["metadata"])
					if object["kind"] == kind && meta["name"] == "operator" && meta["namespace"] == namespace {
						writeInstallObjects(t, dir, append(objects[:i], objects[i+1:]...))
						return
					}
				}
				t.Fatal("runtime permission fixture not found")
			}})
		}
	}
	for _, kind := range []string{"Job", "Deployment"} {
		for _, field := range []string{"image", "imagePullPolicy", "namespaces", "ingress", "stage", "namespace", "serviceAccount", "bootstrap-mode"} {
			cases = append(cases, invalidReleaseCase{kind + " mismatched " + field, func(t *testing.T, dir string) {
				objects := testInstallObjects(t)
				for _, object := range objects {
					if object["kind"] != kind {
						continue
					}
					meta := objectMap(object["metadata"])
					pod := objectMap(objectMap(objectMap(object["spec"])["template"])["spec"])
					container := objectMap(pod["containers"].([]any)[0])
					switch field {
					case "image":
						container["image"] = "paas-engine/operator:other"
					case "imagePullPolicy":
						container["imagePullPolicy"] = "IfNotPresent"
					case "stage":
						objectMap(meta["labels"])["paas.mhmirzaei.ir/install-stage"] = "other"
					case "namespace":
						meta["namespace"] = "other-system"
					case "serviceAccount":
						pod["serviceAccountName"] = "unrelated"
					case "namespaces", "ingress":
						args := container["args"].([]any)
						prefix, value := "--namespaces=", "--namespaces=outside-scope"
						if field == "ingress" {
							prefix, value = "--ingress-class=", "--ingress-class=other"
						}
						for i, arg := range args {
							if strings.HasPrefix(arg.(string), prefix) {
								args[i] = value
							}
						}
					case "bootstrap-mode":
						args := container["args"].([]any)
						if kind == "Job" {
							var filtered []any
							for _, arg := range args {
								if arg != "--bootstrap-only" {
									filtered = append(filtered, arg)
								}
							}
							container["args"] = filtered
						} else {
							container["args"] = append(args, "--bootstrap-only")
						}
					}
				}
				writeInstallObjects(t, dir, objects)
			}})
		}
	}
	for _, defect := range []string{"CRD group", "CRD scope", "CRD storage", "CRD schema", "Service selector", "binding reference", "runtime RBAC", "duplicate resource", "Namespace", "Secret"} {
		cases = append(cases, invalidReleaseCase{defect, func(t *testing.T, dir string) {
			objects := testInstallObjects(t)
			for _, object := range objects {
				if object["kind"] == "CustomResourceDefinition" {
					spec := objectMap(object["spec"])
					switch defect {
					case "CRD group":
						spec["group"] = "other.test"
					case "CRD scope":
						spec["scope"] = "Cluster"
					case "CRD storage":
						objectMap(spec["versions"].([]any)[0])["storage"] = false
					case "CRD schema":
						delete(objectMap(spec["versions"].([]any)[0]), "schema")
					}
				}
				if defect == "Service selector" && object["kind"] == "Service" {
					objectMap(object["spec"])["selector"] = map[string]any{"app": "unrelated"}
				}
				if defect == "binding reference" && object["kind"] == "RoleBinding" {
					objectMap(object["roleRef"])["name"] = "unrelated"
				}
				if defect == "runtime RBAC" && object["kind"] == "Role" && objectMap(object["metadata"])["name"] == "operator" {
					object["rules"] = []any{}
				}
			}
			switch defect {
			case "duplicate resource":
				objects = append(objects, objects[0])
			case "Namespace", "Secret":
				objects = append(objects, map[string]any{"apiVersion": "v1", "kind": defect, "metadata": map[string]any{"name": "synthetic-extra"}})
			}
			writeInstallObjects(t, dir, objects)
		}})
	}
	for _, defect := range []string{"missing manifest", "multiple images", "reference", "config digest", "platform", "source label", "missing layer", "layer digest", "non-tar layer"} {
		cases = append(cases, invalidReleaseCase{"archive " + defect, func(t *testing.T, dir string) {
			mutateTestArchive(t, dir, func(entries map[string][]byte) {
				var images []map[string]any
				if err := json.Unmarshal(entries["manifest.json"], &images); err != nil {
					t.Fatal(err)
				}
				configName := images[0]["Config"].(string)
				layerName := images[0]["Layers"].([]any)[0].(string)
				switch defect {
				case "missing manifest":
					delete(entries, "manifest.json")
					return
				case "multiple images":
					images = append(images, images[0])
				case "reference":
					images[0]["RepoTags"] = []string{"paas-engine/operator:other"}
				case "config digest":
					entries[configName] = append(entries[configName], '\n')
				case "missing layer":
					delete(entries, layerName)
				case "layer digest":
					entries[layerName] = testTar(t, map[string][]byte{"different": []byte("different layer")})
				case "platform", "source label", "non-tar layer":
					var config map[string]any
					if err := json.Unmarshal(entries[configName], &config); err != nil {
						t.Fatal(err)
					}
					if defect == "platform" {
						config["architecture"] = "amd64"
					}
					if defect == "source label" {
						objectMap(objectMap(config["config"])["Labels"])["org.opencontainers.image.revision"] = strings.Repeat("b", 40)
					}
					if defect == "non-tar layer" {
						entries[layerName] = []byte("not a tar layer")
						objectMap(config["rootfs"])["diff_ids"] = []string{"sha256:" + testDigest(entries[layerName])}
					}
					body := testJSON(t, config)
					newID := testDigest(body)
					delete(entries, configName)
					entries[newID+".json"] = body
					images[0]["Config"] = newID + ".json"
					metaPath := filepath.Join(dir, "metadata.txt")
					oldMeta := readTestFile(t, metaPath)
					oldID := testMetadata(t, oldMeta)["image_id"]
					writeTestFile(t, metaPath, bytes.ReplaceAll(oldMeta, []byte(oldID), []byte("sha256:"+newID)))
				}
				entries["manifest.json"] = testJSON(t, images)
			})
		}})
	}
	return cases
}

func TestRejectIncompleteOrMismatchedRelease(t *testing.T) {
	for _, tc := range invalidReleaseCases() {
		t.Run(tc.name, func(t *testing.T) {
			dir := testBasePackage(t)
			tc.mutate(t, dir)
			before := map[string][]byte{}
			for _, name := range testAssets {
				info, err := os.Lstat(filepath.Join(dir, name))
				if err == nil && info.Mode().IsRegular() {
					before[name] = readTestFile(t, filepath.Join(dir, name))
				}
			}
			if err := Prepare(dir, testVersion, testSource); err == nil {
				t.Error("invalid package accepted")
			}
			for name, body := range before {
				if !bytes.Equal(body, readTestFile(t, filepath.Join(dir, name))) {
					t.Errorf("failed validation modified input %s", name)
				}
			}
			if _, err := os.Lstat(filepath.Join(dir, "SHA256SUMS")); !os.IsNotExist(err) {
				t.Error("failed preparation left a publish-ready checksum file")
			}
		})
	}
	for _, version := range []string{"", "v1.2.3", "operator-v01.2.3", "operator-v1.02.3", "operator-v1.2.03", "operator-v1.2", "operator-v1.2.3-rc.1", "operator-v1.2.3/extra"} {
		t.Run("invalid version "+version, func(t *testing.T) {
			dir := testBasePackage(t)
			if err := Prepare(dir, version, testSource); err == nil {
				t.Error("invalid explicit release version accepted")
			}
			if _, err := os.Stat(filepath.Join(dir, "SHA256SUMS")); !os.IsNotExist(err) {
				t.Error("invalid version produced checksums")
			}
		})
	}
	for _, source := range []string{"", "0123456", strings.Repeat("A", 40), strings.Repeat("g", 40), testSource + "0"} {
		t.Run("invalid source "+source, func(t *testing.T) {
			dir := testBasePackage(t)
			if err := Prepare(dir, testVersion, source); err == nil {
				t.Error("invalid explicit source accepted")
			}
			if _, err := os.Stat(filepath.Join(dir, "SHA256SUMS")); !os.IsNotExist(err) {
				t.Error("invalid source produced checksums")
			}
		})
	}
	for _, output := range []string{"checksum", "release metadata"} {
		t.Run("existing "+output, func(t *testing.T) {
			dir := testBasePackage(t)
			if output == "checksum" {
				writeTestFile(t, filepath.Join(dir, "SHA256SUMS"), []byte("existing bytes\n"))
			} else {
				path := filepath.Join(dir, "metadata.txt")
				writeTestFile(t, path, append(readTestFile(t, path), []byte("release_version="+testVersion+"\n")...))
			}
			before := readTestFile(t, filepath.Join(dir, "metadata.txt"))
			if err := Prepare(dir, testVersion, testSource); err == nil {
				t.Error("existing prepared output accepted")
			}
			if !bytes.Equal(before, readTestFile(t, filepath.Join(dir, "metadata.txt"))) {
				t.Error("rejection overwrote metadata")
			}
			if output == "checksum" && string(readTestFile(t, filepath.Join(dir, "SHA256SUMS"))) != "existing bytes\n" {
				t.Error("rejection overwrote checksum output")
			}
		})
	}
}

func TestVerifyDownloadedReleaseChecksums(t *testing.T) {
	t.Run("exact prepared package", func(t *testing.T) {
		if err := Verify(testPreparedPackage(t), testVersion, testSource); err != nil {
			t.Fatalf("valid downloaded package rejected: %v", err)
		}
	})
	for _, tc := range invalidReleaseCases() {
		t.Run(tc.name, func(t *testing.T) {
			dir := testPreparedPackage(t)
			tc.mutate(t, dir)
			if err := Verify(dir, testVersion, testSource); err == nil {
				t.Error("invalid downloaded package accepted")
			}
		})
	}
	// These have internally correct hashes: verification must not be just sha256sum.
	for _, tc := range invalidReleaseCases() {
		missingFile := false
		for _, name := range testAssets {
			missingFile = missingFile || tc.name == "missing "+name
		}
		if missingFile || strings.HasPrefix(tc.name, "directory ") || strings.HasPrefix(tc.name, "symlink ") {
			continue
		}
		t.Run("rehashed "+tc.name, func(t *testing.T) {
			dir := testPreparedPackage(t)
			tc.mutate(t, dir)
			rewriteTestChecksums(t, dir)
			if err := Verify(dir, testVersion, testSource); err == nil {
				t.Error("hash-consistent but semantically invalid package accepted")
			}
		})
	}
	for _, field := range []string{"release_version", "target_namespaces", "ingress_class"} {
		t.Run("rehashed release metadata "+field, func(t *testing.T) {
			dir := testPreparedPackage(t)
			meta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
			replaceTestText(t, dir, "metadata.txt", field+"="+meta[field], field+"=unrelated")
			rewriteTestChecksums(t, dir)
			if err := Verify(dir, testVersion, testSource); err == nil {
				t.Error("release metadata mismatch accepted")
			}
		})
	}
	for _, defect := range []string{"missing", "empty", "omitted asset", "duplicate", "extra", "path", "absolute path", "malformed hash", "wrong digest", "wrong separator", "reordered"} {
		t.Run("checksums "+defect, func(t *testing.T) {
			dir := testPreparedPackage(t)
			path := filepath.Join(dir, "SHA256SUMS")
			body := string(readTestFile(t, path))
			lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
			switch defect {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "empty":
				body = ""
			case "omitted asset":
				body = strings.Join(lines[:2], "\n") + "\n"
			case "duplicate":
				body += lines[0] + "\n"
			case "extra":
				body += strings.Repeat("0", 64) + "  unexpected.txt\n"
			case "path":
				body = strings.ReplaceAll(body, "  install.yaml", "  ../install.yaml")
			case "absolute path":
				body = strings.ReplaceAll(body, "  install.yaml", "  /install.yaml")
			case "malformed hash":
				body = "not-a-sha256" + body[64:]
			case "wrong digest":
				body = strings.Repeat("0", 64) + body[64:]
			case "wrong separator":
				body = strings.ReplaceAll(body, "  ", " ")
			case "reordered":
				body = lines[2] + "\n" + lines[1] + "\n" + lines[0] + "\n"
			}
			if defect != "missing" {
				writeTestFile(t, path, []byte(body))
			}
			if err := Verify(dir, testVersion, testSource); err == nil {
				t.Error("invalid checksum list accepted")
			}
		})
	}
	for _, kind := range []string{"symlink", "directory"} {
		t.Run("checksum "+kind, func(t *testing.T) {
			dir := testPreparedPackage(t)
			path := filepath.Join(dir, "SHA256SUMS")
			body := readTestFile(t, path)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if kind == "directory" {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				target := filepath.Join(t.TempDir(), "checksums")
				writeTestFile(t, target, body)
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			if err := Verify(dir, testVersion, testSource); err == nil {
				t.Error("nonregular checksum asset accepted")
			}
		})
	}
	for _, identity := range []struct{ version, source string }{
		{"operator-v1.2.4", testSource}, {testVersion, strings.Repeat("a", 40)}, {"", testSource}, {testVersion, ""},
	} {
		t.Run("requested identity "+identity.version+identity.source, func(t *testing.T) {
			if err := Verify(testPreparedPackage(t), identity.version, identity.source); err == nil {
				t.Error("wrong requested release identity accepted")
			}
		})
	}
}
