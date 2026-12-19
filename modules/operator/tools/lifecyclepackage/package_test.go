package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestBuildCoordinatedLifecyclePackage describes: Build coordinated lifecycle package
//
// Given explicit supported version/source/digest image/platform1.37/all-namespace identity and synthetic canonical HTTPS inventory, Build deterministically produces install.json Kubernetes List, strict metadata.json and exact ordered SHA256SUMS. Runtime and bootstrap use identical five official network settings; selected-class get-only pair is conditional HTTPS, middleware cleanup permissions unconditional. Preserve all other canonical resource semantics. Fixtures are not accepted/integrated branch or live-installation evidence.
func TestBuildCoordinatedLifecyclePackage(t *testing.T) {
	isolateClients(t)
	for _, version := range []string{"operator-v0.2.0", "operator-v0.2.1"} {
		t.Run(version, func(t *testing.T) {
			options := supportedOptions(version)
			if version == "operator-v0.2.1" {
				options.SourceRevision = strings.Repeat("c", 64)
			}
			input, source := canonicalInput(t)
			before := bytes.Clone(input)
			artifacts, err := Build(input, options)
			if err != nil {
				t.Fatalf("Build rejected supported synthetic canonical input: %v", err)
			}
			if !bytes.Equal(input, before) {
				t.Error("Build modified caller-owned input bytes")
			}
			again, err := Build(input, options)
			if err != nil || !bytes.Equal(artifacts.InstallJSON, again.InstallJSON) ||
				!bytes.Equal(artifacts.MetadataJSON, again.MetadataJSON) || !bytes.Equal(artifacts.SHA256SUMS, again.SHA256SUMS) {
				t.Error("identical input and identity must produce deterministic artifact bytes")
			}
			actualMetadata := decodeObject(t, artifacts.MetadataJSON)
			assertJSONEqual(t, actualMetadata, expectedMetadata(t, options, source), "exact metadata schema, identity, catalogue, and CRD fingerprint")
			expectedSums := artifacts
			rechecksum(&expectedSums)
			if !bytes.Equal(artifacts.SHA256SUMS, expectedSums.SHA256SUMS) {
				t.Error("checksums must be exactly two ordered lowercase SHA-256 records with two spaces and final newlines")
			}
			if got := len(decodeItems(t, artifacts)); got != len(source) {
				t.Errorf("embedded resource count = %d, want %d manifest-origin resources only", got, len(source))
			}
			assertPreserved(t, artifacts, options)
			if err := Verify(artifacts, options); err != nil {
				t.Errorf("built supported package must verify against explicit identity: %v", err)
			}
		})
	}
	t.Run("separate-value-network-bindings", func(t *testing.T) {
		_, source := canonicalInput(t)
		for _, item := range source {
			if item["kind"] != "Job" && item["kind"] != "Deployment" {
				continue
			}
			container := firstContainer(item)
			var args []any
			for _, arg := range container["args"].([]any) {
				flag, value, found := strings.Cut(arg.(string), "=")
				if found && (flag == "--ingress-class" || strings.HasPrefix(flag, "--traefik-") || flag == "--network-mode") {
					args = append(args, flag, value)
				} else {
					args = append(args, arg)
				}
			}
			container["args"] = args
		}
		options := supportedOptions("operator-v0.2.0")
		artifacts, err := Build(inputObjects(t, source), options)
		if err != nil {
			t.Fatalf("Build must accept equivalent separate-value canonical flags: %v", err)
		}
		assertJSONEqual(t, decodeObject(t, artifacts.MetadataJSON)["configuration"], configuration(), "configuration from separate-value flags")
		// Network flag spelling and all unrelated arguments must remain unchanged.
		assertObjectsPreserved(t, decodeItems(t, artifacts), source, options)
	})
}

// TestVerifyExactLifecycleChecksumsAndAssetIdentity describes: Verify exact lifecycle checksums and asset identity
//
// Verify valid built artifacts against explicit expected identity; reject corrupt bytes/checksums, unexpected schema/keys, mixed source/version/image/platform/predecessor, missing/duplicate/unknown/misstaged resources, inconsistent workload flags and mutable/tagged images. Exact platform linux/arm64 and Kubernetes1.37; initial version pair operator-v0.2.0 none, operator-v0.2.1 from operator-v0.2.0, no legacy migration. Hash .spec of Application CRD using agreed sorted compact jq bytes with newline; no cluster or publisher-authentication claim.
func TestVerifyExactLifecycleChecksumsAndAssetIdentity(t *testing.T) {
	isolateClients(t)
	options := supportedOptions("operator-v0.2.0")
	reference := referenceArtifacts(t, options)
	t.Run("reference-fixture-preservation-self-check", func(t *testing.T) {
		assertPreserved(t, reference, options)
	})
	t.Run("accept-valid-independent-reference", func(t *testing.T) {
		if err := Verify(reference, options); err != nil {
			t.Fatalf("Verify rejected independently assembled schema-v1 reference: %v", err)
		}
	})
	t.Run("accept-supported-predecessor", func(t *testing.T) {
		next := supportedOptions("operator-v0.2.1")
		next.SourceRevision = strings.Repeat("c", 64)
		if err := Verify(referenceArtifacts(t, next), next); err != nil {
			t.Fatalf("Verify rejected supported 0.2.1 identity with full 64-hex source: %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		edit func(*Artifacts)
	}{
		{"changed-install-bytes", func(a *Artifacts) { a.InstallJSON = append(a.InstallJSON, ' ') }},
		{"changed-metadata-bytes", func(a *Artifacts) { a.MetadataJSON = append(a.MetadataJSON, ' ') }},
		{"empty-checksums", func(a *Artifacts) { a.SHA256SUMS = nil }},
		{"reordered-checksums", func(a *Artifacts) {
			lines := strings.Split(strings.TrimSpace(string(a.SHA256SUMS)), "\n")
			a.SHA256SUMS = []byte(lines[1] + "\n" + lines[0] + "\n")
		}},
		{"uppercase-checksums", func(a *Artifacts) {
			lines := strings.Split(string(a.SHA256SUMS), "\n")
			for i := 0; i < 2; i++ {
				lines[i] = strings.ToUpper(lines[i][:64]) + lines[i][64:]
			}
			a.SHA256SUMS = []byte(strings.Join(lines, "\n"))
		}},
		{"one-space-checksum-separator", func(a *Artifacts) {
			a.SHA256SUMS = bytes.ReplaceAll(a.SHA256SUMS, []byte("  "), []byte(" "))
		}},
		{"extra-checksum-record", func(a *Artifacts) { a.SHA256SUMS = append(a.SHA256SUMS, a.SHA256SUMS...) }},
		{"missing-final-checksum-newline", func(a *Artifacts) { a.SHA256SUMS = bytes.TrimSuffix(a.SHA256SUMS, []byte("\n")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			artifacts := cloneArtifacts(reference)
			tc.edit(&artifacts)
			if err := Verify(artifacts, options); err == nil {
				t.Error("Verify accepted a corrupt or noncanonical checksum envelope")
			}
		})
	}
	for _, tc := range []struct {
		name string
		edit func(object)
	}{
		{"unknown-schema", func(m object) { m["schemaVersion"] = 2 }},
		{"string-schema", func(m object) { m["schemaVersion"] = "1" }},
		{"unknown-key", func(m object) { m["unrecognized"] = true }},
		{"missing-required-key", func(m object) { delete(m, "sourceRevision") }},
		{"mixed-version", func(m object) { m["version"] = "operator-v0.2.1" }},
		{"mixed-source", func(m object) { m["sourceRevision"] = strings.Repeat("d", 40) }},
		{"unsupported-platform", func(m object) { m["platform"] = "linux/amd64" }},
		{"unsupported-kubernetes-minor", func(m object) { m["kubernetesMinor"] = "1.36" }},
		{"wrong-component", func(m object) { m["component"] = "application" }},
		{"wrong-scope", func(m object) { m["scope"] = "namespace-list" }},
		{"wrong-namespace", func(m object) { m["namespace"] = "other-system" }},
		{"unsupported-predecessor", func(m object) { m["upgradeFrom"] = "operator-v0.1.0" }},
		{"image-digest-mismatch", func(m object) { m["image"].(map[string]any)["manifestDigest"] = "sha256:" + strings.Repeat("e", 64) }},
		{"extra-image-key", func(m object) { m["image"].(map[string]any)["tag"] = "latest" }},
		{"configuration-extra-key", func(m object) { m["configuration"].(map[string]any)["publicPort"] = 443 }},
		{"configuration-mismatch", func(m object) { m["configuration"].(map[string]any)["ingressClass"] = "other-class" }},
		{"configuration-missing-key", func(m object) { delete(m["configuration"].(map[string]any), "networkMode") }},
		{"crd-fingerprint-mismatch", func(m object) { m["applicationCRDSpecSHA256"] = "sha256:" + strings.Repeat("0", 64) }},
		{"missing-descriptor", func(m object) { m["resources"] = m["resources"].([]any)[1:] }},
		{"duplicate-descriptor", func(m object) { m["resources"] = append(m["resources"].([]any), m["resources"].([]any)[0]) }},
		{"unknown-descriptor-key", func(m object) { m["resources"].([]any)[0].(map[string]any)["pointer"] = "/spec" }},
		{"unsorted-descriptors", func(m object) {
			r := m["resources"].([]any)
			r[0], r[1] = r[1], r[0]
		}},
		{"retain-non-crd", func(m object) {
			for _, raw := range m["resources"].([]any) {
				r := raw.(map[string]any)
				if r["id"] == "operator-deployment" {
					r["retain"] = true
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := cloneArtifacts(reference)
			m := decodeObject(t, a.MetadataJSON)
			tc.edit(m)
			a.MetadataJSON = encodeJSON(t, m)
			rechecksum(&a) // semantic rejection must not rely on an old checksum
			if err := Verify(a, options); err == nil {
				t.Error("Verify accepted schema/identity/catalogue mismatch with recomputed checksums")
			}
		})
	}
	for _, tc := range assetMutations() {
		t.Run("rehash-"+tc.name, func(t *testing.T) {
			a := cloneArtifacts(reference)
			items := decodeItems(t, a)
			items = tc.edit(t, items)
			list := decodeObject(t, a.InstallJSON)
			list["items"] = items
			a.InstallJSON = encodeJSON(t, list)
			rechecksum(&a)
			if err := Verify(a, options); err == nil {
				t.Error("Verify accepted invalid resource semantics after recomputing checksums")
			}
		})
	}
	for _, tc := range invalidOptions() {
		t.Run("expected-"+tc.name, func(t *testing.T) {
			expected := options
			tc.edit(&expected)
			if err := Verify(reference, expected); err == nil {
				t.Error("Verify accepted identity inconsistent with explicit external expectation")
			}
		})
	}
}

// TestPreserveCanonicalResourcesOutsideAllowedDeliveryBindings describes: Preserve canonical resources outside allowed delivery bindings
//
// Only installation labels/annotations, pod-template markers, fixed bootstrap identity env variables and IfNotPresent imagePullPolicy may differ from decoded canonical input. Do not synthesize app routes/Middleware/CRDs or change selectors/backend/RBAC/probes/ports. Reject conflicting preexisting markers and identity env values, nested lists/live UID/resourceVersion/status/unrecognized placeholders, missing all-namespace scope or middleware cleanup rights. Canonical selected-class ClusterRole/Binding operator-ingress-class are runtime stage and restricted to selected IngressClass/get only; final source inventory awaits accepted #34/#36/#37.
func TestPreserveCanonicalResourcesOutsideAllowedDeliveryBindings(t *testing.T) {
	isolateClients(t)
	options := supportedOptions("operator-v0.2.0")
	t.Run("preserve-canonical-semantics", func(t *testing.T) {
		input, _ := canonicalInput(t)
		a, err := Build(input, options)
		if err != nil {
			t.Fatalf("Build must clone valid canonical objects before preservation can be checked: %v", err)
		}
		assertPreserved(t, a, options)
	})
	for _, tc := range assetMutations() {
		t.Run(tc.name, func(t *testing.T) {
			_, items := canonicalInput(t)
			items = tc.edit(t, items)
			if _, err := Build(inputObjects(t, items), options); err == nil {
				t.Error("Build accepted invalid canonical identity, binding, permission, or live/template data")
			}
		})
	}
	for _, tc := range invalidOptions() {
		t.Run(tc.name, func(t *testing.T) {
			input, _ := canonicalInput(t)
			options := options
			tc.edit(&options)
			if _, err := Build(input, options); err == nil {
				t.Error("Build accepted unsupported or incomplete explicit identity")
			}
		})
	}
	t.Run("jq-is-an-existing-prerequisite", func(t *testing.T) {
		input, _ := canonicalInput(t)
		t.Setenv("PATH", t.TempDir())
		_, err := Build(input, options)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "jq") {
			t.Error("missing jq must produce an explicit prerequisite error, not installation or generic success")
		}
	})
}

func cloneArtifacts(a Artifacts) Artifacts {
	return Artifacts{bytes.Clone(a.InstallJSON), bytes.Clone(a.MetadataJSON), bytes.Clone(a.SHA256SUMS)}
}

func assertPreserved(t *testing.T, actual Artifacts, options Options) {
	t.Helper()
	_, source := canonicalInput(t)
	assertObjectsPreserved(t, decodeItems(t, actual), source, options)
	list := decodeObject(t, actual.InstallJSON)
	meta := map[string]any{}
	markers(meta, options)
	assertJSONEqual(t, list["metadata"], meta, "List lifecycle markers")
	if len(list) != 4 {
		t.Error("List contains data beyond apiVersion/kind/metadata/items")
	}
}

func assertObjectsPreserved(t *testing.T, actual, source []object, options Options) {
	t.Helper()
	if len(actual) != len(source) {
		t.Fatalf("embedded inventory has %d resources, want %d", len(actual), len(source))
	}
	byID := map[string]object{}
	for _, item := range actual {
		id := identity(item)
		if byID[id] != nil {
			t.Error("output contains duplicate resource identity")
		}
		byID[id] = item
	}
	for _, item := range copyObjects(t, source) {
		got := byID[identity(item)]
		if got == nil {
			t.Errorf("canonical identity missing: %s", identity(item))
			continue
		}
		markers(metadata(item), options)
		if item["kind"] == "Job" || item["kind"] == "Deployment" {
			markers(podTemplate(item)["metadata"].(map[string]any), options)
			firstContainer(item)["imagePullPolicy"] = "IfNotPresent"
			if item["kind"] == "Job" {
				actualContainer := firstContainer(got)
				env, _ := actualContainer["env"].([]any)
				expectedIdentity := map[string]string{
					"PAAS_INSTALLATION_ID": "INSTALLATION_ID", "PAAS_PACKAGE_SCHEMA": "1", "PAAS_RELEASE_VERSION": options.Version,
				}
				var unrelated []any
				seen := map[string]bool{}
				for _, raw := range env {
					entry := raw.(map[string]any)
					name, _ := entry["name"].(string)
					if value, fixed := expectedIdentity[name]; fixed {
						if seen[name] || len(entry) != 2 || entry["value"] != value {
							t.Errorf("invalid/duplicate fixed bootstrap environment binding %s", name)
						}
						seen[name] = true
					} else {
						unrelated = append(unrelated, raw)
					}
				}
				if len(seen) != 3 {
					t.Error("bootstrap identity environment variables are missing")
				}
				// Ignore insertion order of the fixed bindings, but preserve every
				// unrelated env value and its original order.
				actualContainer["env"] = unrelated
			}
		}
		assertJSONEqual(t, got, item, "canonical resource "+identity(item)+" outside allowed delivery bindings")
	}
}

type optionMutation struct {
	name string
	edit func(*Options)
}

func invalidOptions() []optionMutation {
	return []optionMutation{
		{"missing-version", func(o *Options) { o.Version = "" }},
		{"legacy-version", func(o *Options) { o.Version = "operator-v0.1.0" }},
		{"unsupported-version", func(o *Options) { o.Version = "operator-v0.2.2" }},
		{"missing-source", func(o *Options) { o.SourceRevision = "" }},
		{"short-source", func(o *Options) { o.SourceRevision = "abc1234" }},
		{"uppercase-source", func(o *Options) { o.SourceRevision = strings.Repeat("B", 40) }},
		{"mutable-image", func(o *Options) { o.Image = "ghcr.io/example/paas-operator:latest" }},
		{"tagged-and-digested-image", func(o *Options) { o.Image = strings.Replace(testImage, "@", ":tag@", 1) }},
		{"wrong-image-registry", func(o *Options) { o.Image = strings.Replace(testImage, "ghcr.io", "example.invalid", 1) }},
		{"uppercase-image-digest", func(o *Options) {
			o.Image = strings.Replace(testImage, strings.Repeat("a", 64), strings.Repeat("A", 64), 1)
		}},
		{"mixed-image", func(o *Options) {
			o.Image = strings.Replace(testImage, strings.Repeat("a", 64), strings.Repeat("d", 64), 1)
		}},
		{"wrong-platform", func(o *Options) { o.Platform = "linux/amd64" }},
		{"wrong-kubernetes-minor", func(o *Options) { o.KubernetesMinor = "1.36" }},
		{"initial-with-predecessor", func(o *Options) { o.UpgradeFrom = "operator-v0.1.0" }},
		{"upgrade-without-predecessor", func(o *Options) { o.Version, o.UpgradeFrom = "operator-v0.2.1", "none" }},
		{"missing-predecessor", func(o *Options) { o.UpgradeFrom = "" }},
	}
}

type assetMutation struct {
	name string
	edit func(*testing.T, []object) []object
}

func assetMutations() []assetMutation {
	return []assetMutation{
		{"missing-resource", func(_ *testing.T, items []object) []object { return items[1:] }},
		{"duplicate-resource", func(_ *testing.T, items []object) []object { return append(items, items[0]) }},
		{"unknown-resource", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"namespace": "paas-system", "name": "unrecognized"}})
		}},
		{"nested-list", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "v1", "kind": "List", "metadata": map[string]any{}, "items": []any{}})
		}},
		{"namespace-object", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": "paas-system"}})
		}},
		{"arbitrary-secret", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"namespace": "paas-system", "name": "unexpected"}})
		}},
		{"application-route", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "networking.k8s.io/v1", "kind": "Ingress", "metadata": map[string]any{"namespace": "demo", "name": "app"}})
		}},
		{"application-object", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "metadata": map[string]any{"namespace": "demo", "name": "app"}})
		}},
		{"middleware-object", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "traefik.io/v1alpha1", "kind": "Middleware", "metadata": map[string]any{"namespace": "demo", "name": "app"}})
		}},
		{"external-traefik-crd", func(_ *testing.T, items []object) []object {
			return append(items, object{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition", "metadata": map[string]any{"name": "middlewares.traefik.io"}})
		}},
		{"wrong-stage", func(t *testing.T, items []object) []object {
			metadata(findObject(t, items, "ClusterRole", "operator-ingress-class"))["labels"].(map[string]any)[markerPrefix+"install-stage"] = "bootstrap"
			return items
		}},
		{"live-uid", func(_ *testing.T, items []object) []object {
			metadata(items[0])["uid"] = "synthetic-live-uid"
			return items
		}},
		{"live-resource-version", func(_ *testing.T, items []object) []object {
			metadata(items[0])["resourceVersion"] = "123"
			return items
		}},
		{"live-status", func(_ *testing.T, items []object) []object { items[0]["status"] = map[string]any{}; return items }},
		{"unknown-placeholder", func(t *testing.T, items []object) []object {
			svc := findObject(t, items, "Service", "operator-webhook")
			metadata(svc)["annotations"].(map[string]any)["example.test/preserve"] = "{{UNRECOGNIZED}}"
			return items
		}},
		{"conflicting-marker", func(_ *testing.T, items []object) []object {
			metadata(items[0])["labels"].(map[string]any)[markerPrefix+"installation-id"] = "other-installation"
			return items
		}},
		{"conflicting-source-annotation", func(_ *testing.T, items []object) []object {
			metadata(items[0])["annotations"] = map[string]any{markerPrefix + "source-revision": strings.Repeat("f", 40)}
			return items
		}},
		{"conflicting-bootstrap-env", func(t *testing.T, items []object) []object {
			c := firstContainer(findObject(t, items, "Job", "operator-bootstrap"))
			c["env"] = append(c["env"].([]any), map[string]any{"name": "PAAS_RELEASE_VERSION", "value": "operator-v0.1.0"})
			return items
		}},
		{"mixed-workload-image", func(t *testing.T, items []object) []object {
			firstContainer(findObject(t, items, "Job", "operator-bootstrap"))["image"] = "ghcr.io/example/paas-operator:latest"
			return items
		}},
		{"missing-allnamespace-scope", func(t *testing.T, items []object) []object {
			c := firstContainer(findObject(t, items, "Deployment", "operator"))
			c["args"] = c["args"].([]any)[1:]
			return items
		}},
		{"fixed-namespace-list", func(t *testing.T, items []object) []object {
			c := firstContainer(findObject(t, items, "Deployment", "operator"))
			c["args"] = append(c["args"].([]any), "--namespaces=demo")
			return items
		}},
		{"mixed-network-values", func(t *testing.T, items []object) []object {
			c := firstContainer(findObject(t, items, "Job", "operator-bootstrap"))
			c["args"] = append(c["args"].([]any)[:6], "--traefik-certificate-resolver=other")
			return items
		}},
		{"noncanonical-http-mode", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--network-mode", "http")
		}},
		{"unsupported-network-mode", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--network-mode", "unknown-mode")
		}},
		{"invalid-ingress-class-name", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--ingress-class", "Invalid/Class")
		}},
		{"empty-traefik-identifier", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--traefik-certificate-resolver", "")
		}},
		{"invalid-traefik-identifier", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--traefik-certificate-resolver", "contains spaces")
		}},
		{"oversized-traefik-identifier", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--traefik-certificate-resolver", strings.Repeat("a", 64))
		}},
		{"same-traefik-entrypoints", func(_ *testing.T, items []object) []object {
			return replaceBinding(items, "--traefik-https-entrypoint", "web")
		}},
		{"duplicate-network-flag", func(t *testing.T, items []object) []object {
			c := firstContainer(findObject(t, items, "Deployment", "operator"))
			c["args"] = append(c["args"].([]any), "--ingress-class=edge-main")
			return items
		}},
		{"malformed-network-flag", func(t *testing.T, items []object) []object {
			c := firstContainer(findObject(t, items, "Deployment", "operator"))
			c["args"] = append(c["args"].([]any), "--traefik-certificate-resolver")
			return items
		}},
		{"broad-ingressclass-read", func(t *testing.T, items []object) []object {
			rule := findObject(t, items, "ClusterRole", "operator-ingress-class")["rules"].([]any)[0].(map[string]any)
			rule["verbs"] = []any{"get", "list", "watch"}
			return items
		}},
		// Aggregation is another source of effective permissions: unchanged
		// explicit rules do not bound a role that selects every ClusterRole.
		// Each case is exercised by both Build and independently rehashed Verify.
		{"aggregation-selected-class", func(t *testing.T, items []object) []object {
			findObject(t, items, "ClusterRole", "operator-ingress-class")["aggregationRule"] = map[string]any{
				"clusterRoleSelectors": []any{map[string]any{}},
			}
			return items
		}},
		{"aggregation-operator", func(t *testing.T, items []object) []object {
			findObject(t, items, "ClusterRole", "operator")["aggregationRule"] = map[string]any{
				"clusterRoleSelectors": []any{map[string]any{}},
			}
			return items
		}},
		{"aggregation-bootstrap", func(t *testing.T, items []object) []object {
			findObject(t, items, "ClusterRole", "operator-bootstrap")["aggregationRule"] = map[string]any{
				"clusterRoleSelectors": []any{map[string]any{}},
			}
			return items
		}},
		{"wrong-selected-class", func(t *testing.T, items []object) []object {
			findObject(t, items, "ClusterRole", "operator-ingress-class")["rules"].([]any)[0].(map[string]any)["resourceNames"] = []any{"other-class"}
			return items
		}},
		{"unbounded-selected-class", func(t *testing.T, items []object) []object {
			rule := findObject(t, items, "ClusterRole", "operator-ingress-class")["rules"].([]any)[0].(map[string]any)
			delete(rule, "resourceNames")
			return items
		}},
		{"wrong-selected-class-subject", func(t *testing.T, items []object) []object {
			findObject(t, items, "ClusterRoleBinding", "operator-ingress-class")["subjects"].([]any)[0].(map[string]any)["namespace"] = "other-system"
			return items
		}},
		{"missing-middleware-cleanup", func(t *testing.T, items []object) []object {
			role := findObject(t, items, "ClusterRole", "operator")
			rules := role["rules"].([]any)
			role["rules"] = rules[:len(rules)-1]
			return items
		}},
		{"excess-middleware-permission", func(t *testing.T, items []object) []object {
			rules := findObject(t, items, "ClusterRole", "operator")["rules"].([]any)
			rules[len(rules)-1].(map[string]any)["verbs"] = []any{"*"}
			return items
		}},
		{"controller-privileges", func(t *testing.T, items []object) []object {
			role := findObject(t, items, "ClusterRole", "operator")
			role["rules"] = append(role["rules"].([]any), map[string]any{
				"apiGroups": []any{"traefik.io"}, "resources": []any{"ingressroutes"}, "verbs": []any{"*"},
			})
			return items
		}},
	}
}

func replaceBinding(items []object, flag, value string) []object {
	for _, item := range items {
		if item["kind"] != "Deployment" && item["kind"] != "Job" {
			continue
		}
		args := firstContainer(item)["args"].([]any)
		for i, raw := range args {
			if strings.HasPrefix(raw.(string), flag+"=") {
				args[i] = flag + "=" + value
			}
		}
	}
	return items
}
