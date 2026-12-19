package paasctl

import (
	"encoding/json"
	"strings"
	"testing"
)

// Synthetic package inputs are made by the offline adapter. Expected behavior
// below comes from the Planner's contracts, not the adapter's output.
func TestVerifyPackageIdentityAndPreflightBeforeMutations(t *testing.T) {
	executionAssertSnapshot(t)
	cases := []struct {
		mode, observed string
		codes          []int
		extra          []string
	}{
		{"bad-checksum", "download:SHA256SUMS", []int{3, 4}, nil},
		{"package-mixed-version", "download:metadata.json", []int{3, 4}, nil},
		{"package-mixed-source", "download:install.json", []int{3, 4}, nil},
		{"package-mutable-image", "download:install.json", []int{3, 4}, nil},
		{"package-mixed-image", "download:install.json", []int{3, 4}, nil},
		{"package-platform", "download:metadata.json", []int{3, 4}, nil},
		{"package-kubernetes", "download:metadata.json", []int{3, 4}, nil},
		{"package-scope", "download:metadata.json", []int{3, 4}, nil},
		{"package-unknown-catalogue", "download:metadata.json", []int{3, 4}, nil},
		{"package-misstaged", "download:metadata.json", []int{3, 4}, nil},
		{"package-inconsistent-flags", "download:install.json", []int{3, 4}, nil},
		{"download-install.json", "download-failed", []int{3}, nil},
		{"download-metadata.json", "download-failed", []int{3}, nil},
		{"download-SHA256SUMS", "download-failed", []int{3}, nil},
		{"unsupported-api", "version", []int{3}, nil},
		{"unsupported-architecture", "get:Node", []int{3}, nil},
		{"mixed-node-architecture", "get:Node", []int{3}, nil},
		{"unsupported-os", "get:Node", []int{3}, nil},
		{"permission-denied", "permission-denied", []int{3}, nil},
		{"foreign-resource", "get:ClusterRole", []int{4}, nil},
		{"legacy-installation", "get", []int{4}, nil},
		{"partial-installation", "get", []int{4, 5}, nil},
		{"image-unavailable", "image-unavailable", []int{3}, nil},
		{"registry-auth-failure", "registry-token-failed", []int{3}, nil},
		{"registry-network-failure", "registry-network-failed", []int{3}, nil},
		{"invalid-http-options", "", []int{2}, []string{"--network-mode", "http", "--traefik-certificate-resolver", "nondefault"}},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			r := executionInstall(t, tc.mode, tc.extra...)
			result := r.result(t)
			ok := false
			for _, code := range tc.codes {
				ok = ok || r.exit == code
			}
			if !ok {
				t.Errorf("preflight exit=%d, want %v; message=%q", r.exit, tc.codes, result.Message)
			}
			if result.Status != "error" || strings.TrimSpace(result.Message) == "" {
				t.Error("rejected preflight must explain an error")
			}
			if len(r.mutations()) != 0 {
				t.Error("discoverable preflight failure attempted mutations")
			}
			if len(result.CompletedStages) != 0 {
				t.Error("preflight refusal claims completed execution stages")
			}
			if len(result.Changes) != 0 {
				t.Error("preflight refusal reports changes despite zero actual mutations")
			}
			if tc.observed != "" && !r.hasEvent(tc.observed) {
				t.Errorf("negative did not reach the relevant fake-client precondition (%s)", tc.observed)
			}
			for _, o := range executionMap(r.state["objects"]) {
				obj := executionMap(o)
				if obj["kind"] == "Application" {
					t.Error("preflight persisted an Application")
				}
			}
		})
	}
}

func TestInstallStagesAreOrderedAndAdmissionIsActuallyChecked(t *testing.T) {
	executionAssertSnapshot(t)
	for _, tc := range []struct {
		name, mode string
		extra      []string
		fails      bool
	}{
		{"http-success", "ok", nil, false},
		{"https-custom-settings", "ok", []string{"--network-mode", "traefik-https",
			"--traefik-http-entrypoint", "http_alt", "--traefik-https-entrypoint", "https_alt",
			"--traefik-certificate-resolver", "resolver_alt"}, false},
		{"admission-backend-failure", "admission-unavailable", nil, true},
		{"fail-open-webhook-rejected", "webhook-ignore", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := executionInstall(t, tc.mode, tc.extra...)
			v := r.result(t)
			wantExit, wantStatus := 0, "success"
			if tc.fails {
				wantExit, wantStatus = 5, "error"
			}
			if r.exit != wantExit || v.Status != wantStatus {
				t.Errorf("install exit/status=%d/%s, want %d/%s; message=%q", r.exit, v.Status, wantExit, wantStatus, v.Message)
			}
			t.Logf("observed exit=%d mutations=%d completedStages=%d failedStage=%q message=%q",
				r.exit, len(r.mutations()), len(v.CompletedStages), v.FailedStage, v.Message)
			// Every positive case must reach the real operation, not merely return a
			// nonzero read-only placeholder or a fabricated Job-only success.
			if len(r.mutations()) == 0 {
				t.Fatal("complete noninteractive install performed no required stage mutations")
			}
			for _, name := range []string{"install.json", "metadata.json", "SHA256SUMS"} {
				if !r.hasEvent("download:" + name) {
					t.Errorf("execution never downloaded the fixed release asset %s", name)
				}
			}
			if r.state["imageChecked"] != true {
				t.Error("execution did not check fake digest-image availability")
			}
			if r.state["registryTokenIssued"] != true || r.state["registryAuthenticated"] != true {
				t.Error("public image availability was not verified with anonymous GHCR Bearer authentication")
			}
			for _, call := range r.calls {
				for _, arg := range call.Args {
					if strings.Contains(strings.ToLower(arg), "authorization:") {
						t.Error("registry credential/header was passed in argv instead of trusted config stdin")
					}
				}
			}
			if len(v.Missing) != 0 || len(v.Changes) == 0 {
				t.Error("complete --yes execution must report changes, not missing input/questions")
			}
			recObject := r.object("ConfigMap", "paasctl-installation")
			if recObject == nil {
				t.Fatal("execution never persisted the installation receipt")
			}
			rec := executionReceipt(t, recObject)
			iid := executionString(rec, "installationId")
			if rec["schemaVersion"] != float64(1) || iid == "" || iid == "INSTALLATION_ID" {
				t.Error("state must have schema-v1 and a concrete installation ID")
			}
			recordMeta := executionMap(recObject["metadata"])
			if executionMap(recordMeta["labels"])["app.kubernetes.io/managed-by"] != "paas-engine" ||
				executionMap(recordMeta["labels"])[executionPrefix+"installation-id"] != iid ||
				executionMap(recordMeta["annotations"])[executionPrefix+"package-schema"] != "1" {
				t.Error("installation record lacks managed-by/installation-id/schema markers")
			}
			op := executionMap(rec["operation"])
			if op == nil || executionOperationID(op) == "" || op["command"] != "install" || executionJobName(op) == "" {
				t.Error("record must identify this install operation and its actual Job")
			}
			wantConfig := executionObject{"networkMode": "http", "ingressClass": "edge-main",
				"traefikHttpEntrypoint": "web", "traefikHttpsEntrypoint": "websecure", "traefikCertificateResolver": "letsencrypt"}
			if len(tc.extra) != 0 {
				wantConfig["networkMode"] = "traefik-https"
				wantConfig["traefikHttpEntrypoint"] = "http_alt"
				wantConfig["traefikHttpsEntrypoint"] = "https_alt"
				wantConfig["traefikCertificateResolver"] = "resolver_alt"
			}
			executionAssertEqual(t, rec["configuration"], wantConfig, "persisted five-setting configuration")
			executionAssertEqual(t, op["targetConfiguration"], wantConfig, "operation target configuration")
			executionAssertOrdering(t, r, rec, iid, wantConfig)
			for _, c := range r.calls {
				for _, a := range c.Args {
					if c.Client == "kubectl" && (a == "--all" || a == "--force" || a == "--uid" || strings.HasPrefix(a, "--uid=")) {
						t.Errorf("unsafe/invented mutation option %s", a)
					}
				}
				if c.Client == "kubectl" && c.Mutation && len(c.Args) > 0 {
					for _, a := range c.Args {
						if a == "delete" {
							t.Error("install failure must not trigger automatic destructive rollback")
						}
					}
				}
			}
			if r.object("Namespace", "paas-system") == nil {
				t.Error("missing dedicated namespace was not explicitly created")
			} else if executionMap(executionMap(r.object("Namespace", "paas-system")["metadata"])["labels"])[executionPrefix+"installation-id"] != iid {
				t.Error("new dedicated namespace lacks this installation marker")
			}
			for _, o := range executionMap(r.state["objects"]) {
				if executionMap(o)["kind"] == "Application" {
					t.Error("server-side dry-run probe persisted an Application")
				}
			}
			if tc.fails {
				if v.FailedStage == "" || len(v.CompletedStages) == 0 || strings.TrimSpace(v.Message) == "" {
					t.Error("admission failure needs failed/completed stages and actionable guidance")
				}
				if rec["installedVersion"] != "" || r.state["admissionServed"] == true {
					t.Error("failed admission must not persist installedVersion or claim verified admission")
				}
				if executionStage(op) != v.FailedStage {
					t.Error("persisted operation stage disagrees with machine failedStage")
				}
				for _, s := range v.CompletedStages {
					var stage any
					_ = json.Unmarshal(s, &stage)
					if stage == v.FailedStage {
						t.Error("failed admission stage is also claimed completed")
					}
				}
				if tc.mode == "admission-unavailable" && !r.hasEvent("admission-failed") {
					t.Error("failure scenario did not execute the actual server-side admission probe")
				}
				if r.object("Deployment", "operator") == nil {
					t.Error("admission failure must retain the completed runtime changes")
				}
			} else {
				if rec["installedVersion"] != executionVersion || v.Data["installedVersion"] != executionVersion ||
					v.Data["installationState"] != "installed" {
					t.Error("success must persist and report verified installed version/state")
				}
				if v.FailedStage != "" || len(v.CompletedStages) < 3 {
					t.Error("success must report completed stages and no failed stage")
				}
				if !r.hasEvent("admission-accepted") || r.state["admissionServed"] != true {
					t.Error("success lacks a real server-side dry-run through a fail-closed ready webhook")
				}
				executionAssertPackageReceipt(t, rec["installedPackage"])
			}
			seenStages := map[string]bool{}
			for _, s := range v.CompletedStages {
				id := string(s)
				if seenStages[id] {
					t.Error("completedStages duplicates a completion")
				}
				seenStages[id] = true
			}
			executionAssertEqual(t, op["completedStages"], v.CompletedStages, "persisted/output completed stages")
			executionAssertReceipts(t, r, rec)
		})
	}
}

func executionAssertEqual(t *testing.T, got, want any, label string) {
	t.Helper()
	if string(executionJSON(t, got)) != string(executionJSON(t, want)) {
		t.Errorf("%s mismatch: got %s want %s", label, executionJSON(t, got), executionJSON(t, want))
	}
}

func executionAssertMarkers(t *testing.T, o executionObject, iid string, source bool) {
	t.Helper()
	meta := executionMap(o["metadata"])
	labels, ann := executionMap(meta["labels"]), executionMap(meta["annotations"])
	if labels["app.kubernetes.io/managed-by"] != "paas-engine" || labels[executionPrefix+"installation-id"] != iid ||
		ann[executionPrefix+"package-schema"] != "1" || ann[executionPrefix+"release-version"] != executionVersion {
		t.Errorf("resource %s/%s lacks matching installation/package markers", o["kind"], meta["name"])
	}
	if source && ann[executionPrefix+"source-revision"] != executionSource {
		t.Error("manifest resource source marker does not match verified package")
	}
}

func executionAssertPackageReceipt(t *testing.T, raw any) {
	t.Helper()
	p := executionMap(raw)
	if p == nil || p["version"] != executionVersion || !executionContainsString(p, executionSource) {
		t.Error("successful state lacks exact package version/source receipt")
		return
	}
	if !executionContainsString(p, executionImage) &&
		!(executionContainsString(p, "ghcr.io/mirzawho/paas-engine/operator") && executionContainsString(p, "sha256:"+strings.Repeat("a", 64))) {
		t.Error("receipt image is not the verified immutable digest identity")
	}
	root := executionFixtureRoot(t)
	meta := executionDecode(t, executionRead(t, root+"/package-ghcr-auth-v2/metadata.json"))
	if !executionContainsString(p, executionString(meta, "applicationCRDSpecSHA256")) {
		t.Error("receipt omits the verified CRD spec fingerprint")
	}
	sums := strings.Fields(string(executionRead(t, root+"/package-ghcr-auth-v2/SHA256SUMS")))
	for i := 0; i+1 < len(sums); i += 2 {
		if !executionContainsString(p, sums[i]) && !executionContainsString(p, "sha256:"+sums[i]) {
			t.Errorf("receipt omits verified checksum identity for %s", sums[i+1])
		}
	}
	for _, r := range meta["resources"].([]any) {
		if !executionContainsString(p, executionString(executionMap(r), "id")) {
			t.Error("receipt lacks complete verified recovery catalogue")
		}
	}
}

func executionContainsString(v any, want string) bool {
	switch x := v.(type) {
	case string:
		return x == want
	case map[string]any:
		for k, v := range x {
			if k == want || executionContainsString(v, want) {
				return true
			}
		}
	case []any:
		for _, v := range x {
			if executionContainsString(v, want) {
				return true
			}
		}
	}
	return false
}

func executionAssertOrdering(t *testing.T, r executionRun, rec executionObject, iid string, config executionObject) {
	t.Helper()
	jobAt, runtimeAt, receiptAt, probeAt, installedAt, firstComponentAt := -1, -1, -1, -1, -1, -1
	jobWait, crdWait, runtimeWait := -1, -1, -1
	var job, deployment executionObject
	jobName := executionJobName(executionMap(rec["operation"]))
	for i, c := range r.calls {
		if (c.Event == "wait:Job" || c.Event == "get:Job") && strings.Contains(strings.Join(c.Args, " "), jobName) {
			jobWait = i
		}
		if (c.Event == "wait:CustomResourceDefinition" || c.Event == "get:CustomResourceDefinition") &&
			strings.Contains(strings.Join(c.Args, " "), "applications.paas.mhmirzaei.ir") {
			crdWait = i
		}
		if c.Event == "wait:Deployment" || c.Event == "get:Deployment" {
			runtimeWait = i
		}
		if c.Event == "admission-accepted" || c.Event == "admission-failed" || c.Event == "admission-fail-open" {
			probeAt = i
		}
		if !c.Mutation {
			continue
		}
		for _, o := range executionItems(t, c) {
			meta := executionMap(o["metadata"])
			kind := executionString(o, "kind")
			if kind == "ConfigMap" && meta["name"] == "paasctl-installation" {
				if receiptAt < 0 {
					receiptAt = i
				}
				s := executionReceipt(t, o)
				executionAssertPackageReceipt(t, s["targetPackage"])
				persistedOp := executionMap(s["operation"])
				if executionOperationID(persistedOp) != executionOperationID(executionMap(rec["operation"])) ||
					executionJobName(persistedOp) != jobName {
					t.Error("operation ID/Job changed across persisted execution stages")
				}
				executionAssertEqual(t, persistedOp["targetConfiguration"], config, "persisted operation target configuration")
				if executionString(s, "installedVersion") != "" {
					installedAt = i
				}
				continue
			}
			if kind == "Namespace" {
				continue
			}
			if firstComponentAt < 0 {
				firstComponentAt = i
			}
			executionAssertMarkers(t, o, iid, true)
			if kind == "Job" {
				jobAt, job = i, o
				if meta["name"] != jobName || jobName == "operator-bootstrap" {
					t.Error("created Job identity differs from operation-specific recorded name")
				}
			} else if executionMap(meta["labels"])[executionPrefix+"install-stage"] == "runtime" && runtimeAt < 0 {
				runtimeAt = i
			}
			if kind == "Deployment" {
				deployment = o
			}
		}
	}
	if !(receiptAt >= 0 && jobAt > receiptAt && runtimeAt > jobAt) {
		t.Errorf("stage order must persist operation, create bootstrap Job, then runtime; got %d/%d/%d", receiptAt, jobAt, runtimeAt)
	}
	if firstComponentAt <= receiptAt {
		t.Error("component mutation preceded the persisted operation record")
	}
	for _, asset := range []string{"install.json", "metadata.json", "SHA256SUMS"} {
		downloadAt := -1
		for i, c := range r.calls {
			if c.Event == "download:"+asset {
				downloadAt = i
				break
			}
		}
		firstMutation := -1
		for i, c := range r.calls {
			if c.Mutation {
				firstMutation = i
				break
			}
		}
		if downloadAt < 0 || downloadAt >= firstMutation {
			t.Error("mutation preceded complete release-asset preflight")
		}
	}
	// Readiness checks may be bounded JSON polling rather than kubectl wait.
	if jobWait < 0 || crdWait < 0 || runtimeWait < 0 {
		t.Error("bounded Job Complete/CRD Established/Deployment current-available waits were not observed")
	}
	if jobWait < jobAt || runtimeAt <= jobWait || runtimeWait <= crdWait || (probeAt >= 0 && probeAt <= runtimeWait) {
		t.Error("readiness/admission verification occurred out of stage order")
	}
	if installedAt >= 0 && (probeAt < 0 || installedAt <= probeAt) {
		t.Error("installedVersion was persisted before actual admission verification")
	}
	if !r.hasEvent("get:ValidatingWebhookConfiguration") {
		t.Error("execution did not inspect the actual fail-closed webhook configuration")
	}
	if !r.hasEvent("secret-metadata-read") {
		t.Error("execution did not record dynamic Secret ownership through metadata-only inspection")
	}
	for _, o := range []executionObject{job, deployment} {
		if o == nil {
			t.Error("missing actual bootstrap Job or runtime Deployment")
			continue
		}
		tmpl := executionMap(executionMap(o["spec"])["template"])
		executionAssertMarkers(t, executionObject{"kind": o["kind"], "metadata": tmpl["metadata"]}, iid, true)
		ps := executionMap(tmpl["spec"])
		if ps["imagePullSecrets"] != nil {
			t.Error("public digest-image install must not depend on imagePullSecrets")
		}
		cs, _ := ps["containers"].([]any)
		if len(cs) != 1 {
			t.Error("fixture workload lost its container")
			continue
		}
		c := executionMap(cs[0])
		if c["image"] != executionImage || c["imagePullPolicy"] != "IfNotPresent" {
			t.Error("workload did not use matching verified digest with IfNotPresent policy")
		}
		flags := executionFlags(t, c["args"].([]any))
		for field, flag := range map[string]string{
			"networkMode": "--network-mode", "ingressClass": "--ingress-class",
			"traefikHttpEntrypoint": "--traefik-http-entrypoint", "traefikHttpsEntrypoint": "--traefik-https-entrypoint",
			"traefikCertificateResolver": "--traefik-certificate-resolver",
		} {
			if flags[flag] != config[field] {
				t.Errorf("workload %s differs from requested five-setting configuration", flag)
			}
		}
		if _, ok := flags["--all-namespaces"]; !ok {
			t.Error("synthetic all-namespace workload scope was lost")
		}
		if o["kind"] == "Job" {
			env := map[string]any{}
			for _, e := range c["env"].([]any) {
				v := executionMap(e)
				env[executionString(v, "name")] = v["value"]
			}
			if env["PAAS_INSTALLATION_ID"] != iid || env["PAAS_PACKAGE_SCHEMA"] != "1" || env["PAAS_RELEASE_VERSION"] != executionVersion {
				t.Error("bootstrap identity env differs from persisted/package identity")
			}
		}
	}
	selected := r.object("ClusterRole", "operator-ingress-class")
	if config["networkMode"] == "http" && selected != nil {
		t.Error("HTTP materialization retained HTTPS-only selected-class access")
	}
	if config["networkMode"] == "traefik-https" {
		if selected == nil {
			t.Error("HTTPS materialization omitted selected-class access")
		} else {
			rules := selected["rules"].([]any)
			executionAssertEqual(t, executionMap(rules[0])["resourceNames"], []string{"edge-main"}, "selected IngressClass access")
		}
	}
	for _, kind := range []string{"Secret", "ValidatingWebhookConfiguration"} {
		name := "operator-webhook-tls"
		if kind != "Secret" {
			name = "operator-validating-webhook"
		}
		o := r.object(kind, name)
		if o == nil {
			t.Errorf("simulated package bootstrap did not produce %s", kind)
		} else {
			executionAssertMarkers(t, o, iid, false)
		}
	}
}

func executionAssertReceipts(t *testing.T, r executionRun, rec executionObject) {
	t.Helper()
	receipts, ok := rec["resources"].([]any)
	if !ok || len(receipts) == 0 {
		t.Error("installation record lacks exact observed resource UID receipts")
		return
	}
	allowed := map[string]bool{
		"ServiceAccount/operator-bootstrap": true, "ClusterRole/operator-bootstrap": true,
		"ClusterRoleBinding/operator-bootstrap": true, "Role/operator-bootstrap": true,
		"RoleBinding/operator-bootstrap": true, "Job/" + executionJobName(executionMap(rec["operation"])): true,
		"ServiceAccount/operator": true, "ClusterRole/operator": true, "ClusterRoleBinding/operator": true,
		"Service/operator-webhook": true, "Deployment/operator": true,
		"CustomResourceDefinition/applications.paas.mhmirzaei.ir": true,
		"Secret/operator-webhook-tls":                             true, "ValidatingWebhookConfiguration/operator-validating-webhook": true,
		"ClusterRole/operator-ingress-class": true, "ClusterRoleBinding/operator-ingress-class": true,
	}
	for _, o := range executionMap(r.state["objects"]) {
		obj := executionMap(o)
		if obj["kind"] == "Namespace" || obj["kind"] == "ConfigMap" {
			continue
		}
		m := executionMap(obj["metadata"])
		if !allowed[executionString(obj, "kind")+"/"+executionString(m, "name")] {
			t.Error("install created a resource outside the approved synthetic catalogue")
		}
		found := false
		for _, v := range receipts {
			entry := executionMap(v)
			if entry["kind"] == obj["kind"] && entry["apiVersion"] == obj["apiVersion"] &&
				entry["name"] == m["name"] && executionString(entry, "namespace") == executionString(m, "namespace") &&
				entry["uid"] == m["uid"] && executionString(entry, "id") != "" {
				found = true
			}
		}
		if !found {
			t.Errorf("missing exact UID receipt for %s/%s", obj["kind"], m["name"])
		}
	}
}

func executionOperationID(op executionObject) string {
	if v := executionString(op, "id"); v != "" {
		return v
	}
	return executionString(op, "operationId")
}
func executionJobName(op executionObject) string {
	if v := executionString(op, "jobName"); v != "" {
		return v
	}
	return executionString(op, "bootstrapJobName")
}
func executionStage(op executionObject) string {
	if v := executionString(op, "stage"); v != "" {
		return v
	}
	return executionString(op, "currentStage")
}
