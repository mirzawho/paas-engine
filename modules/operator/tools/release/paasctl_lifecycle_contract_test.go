package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestPaasctlHistoricalRestrictedBuilderPackageAndNetworkBoundaries(t *testing.T) {
	dir := paasctlBuildPackage(t, true)
	objects := paasctlObjects(t, readTestFile(t, filepath.Join(dir, "install.yaml")))
	for _, object := range objects {
		if object["kind"] != "Job" && object["kind"] != "Deployment" {
			continue
		}
		for _, arg := range paasctlArguments(t, object) {
			if strings.HasPrefix(arg, "--network-mode") || strings.HasPrefix(arg, "--traefik-") {
				t.Fatal("historical recipe unexpectedly carries newer network settings")
			}
		}
	}
	meta := testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))
	if meta["target_namespaces"] != testScope || meta["namespace_scope"] != "" {
		t.Fatal("historical recipe did not produce restricted release scope")
	}
	for _, tc := range []struct {
		name   string
		args   []string
		accept bool
	}{
		{"implicit HTTP defaults", nil, true},
		{"explicit HTTP defaults", []string{"--network-mode", "http", "--traefik-http-entrypoint", "web", "--traefik-https-entrypoint", "websecure", "--traefik-certificate-resolver", "letsencrypt"}, true},
		{"unsupported HTTPS", []string{"--network-mode", "traefik-https", "--traefik-certificate-resolver", "fixture-resolver"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"install", "--yes", "--version", testVersion, "--output", "json"}, tc.args...)
			run := paasctlRun(t, dir, "", false, args...)
			paasctlWantDownloads(t, run.calls, testVersion)
			if tc.accept {
				if run.exit != 0 || run.result.Status != "success" {
					t.Errorf("real historical restricted package rejected: exit=%d message=%q", run.exit, run.result.Message)
				}
				var applied []map[string]any
				for _, call := range run.calls {
					if call.Mutation {
						for _, object := range call.Objects {
							if object["kind"] == "Job" || object["kind"] == "Deployment" {
								applied = append(applied, object)
							}
						}
					}
				}
				if len(applied) != 2 {
					t.Error("historical bootstrap/runtime workloads not applied")
				}
				for _, object := range applied {
					var want []string
					for _, original := range objects {
						if original["kind"] == object["kind"] {
							want = paasctlArguments(t, original)
						}
					}
					if !reflect.DeepEqual(paasctlArguments(t, object), want) {
						t.Error("CLI injected unsupported network flags or changed historical namespace scope")
					}
				}
			} else {
				if run.exit == 0 || !regexp.MustCompile(`(?i)(network|settings|https|resolver|unsupported)`).MatchString(run.result.Message) {
					t.Errorf("unrepresentable network settings did not clearly fail: exit=%d message=%q", run.exit, run.result.Message)
				}
				for _, call := range run.calls {
					if call.Mutation {
						t.Error("unrepresentable network settings reached mutation")
					}
				}
			}
		})
	}
}

func TestPaasctlCurrentNetworkSelectionCannotBeSilentlyIgnored(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	run := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json", "--network-mode", "traefik-https", "--traefik-http-entrypoint", "fixture-http", "--traefik-https-entrypoint", "fixture-https", "--traefik-certificate-resolver", "fixture-resolver")
	if run.exit != 0 {
		if !regexp.MustCompile(`(?i)(network|settings|https|resolver|unsupported)`).MatchString(run.result.Message) {
			t.Errorf("unrepresentable settings must clearly reject, not fail an unrelated prerequisite: %q", run.result.Message)
		}
		for _, call := range run.calls {
			if call.Mutation {
				t.Error("unsupported network selection mutated cluster")
			}
		}
		return
	}
	count := 0
	for _, call := range run.calls {
		if call.Mutation {
			for _, object := range call.Objects {
				if object["kind"] != "Job" && object["kind"] != "Deployment" {
					continue
				}
				count++
				args := paasctlArguments(t, object)
				for _, want := range []string{"--network-mode=traefik-https", "--traefik-http-entrypoint=fixture-http", "--traefik-https-entrypoint=fixture-https", "--traefik-certificate-resolver=fixture-resolver"} {
					if !containsString(args, want) {
						t.Errorf("accepted network setting was silently ignored: %s", want)
					}
				}
			}
		}
	}
	if count != 2 {
		t.Error("accepted settings did not reach bootstrap and runtime")
	}
}

func TestPaasctlInstalledStatusUpdatePlanAndConfigurationPreservation(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	installed := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if installed.exit != 0 {
		t.Fatalf("cannot exercise installed lifecycle: real package installation rejected: %q", installed.result.Message)
	}
	status := paasctlRunWithState(t, dir, "", false, installed.state, "status", "--output", "json")
	if status.exit != 0 || status.result.Status != "success" || stringValue(status.result.Data["installedVersion"]) != testVersion {
		t.Error("installed status does not report the completed version")
	}
	paasctlNoChanges(t, status)
	plan := paasctlRunWithState(t, dir, "", false, installed.state, "update", "--plan", "--version", testVersion, "--output", "json")
	if plan.exit != 0 {
		t.Errorf("read-only installed update plan failed: %q", plan.result.Message)
	}
	paasctlNoChanges(t, plan)
	before := mapping(status.result.Data["configuration"])
	if len(before) == 0 {
		t.Fatal("installed status omitted effective configuration")
	}
	if !reflect.DeepEqual(before, mapping(plan.result.Data["configuration"])) {
		t.Error("update plan lost unspecified installed configuration")
	}
	nextDir := t.TempDir()
	for _, name := range append(append([]string{}, testAssets...), "SHA256SUMS") {
		writeTestFile(t, filepath.Join(nextDir, name), readTestFile(t, filepath.Join(dir, name)))
	}
	const nextVersion = "operator-v1.2.4"
	replaceTestText(t, nextDir, "metadata.txt", "release_version="+testVersion, "release_version="+nextVersion)
	rewriteTestChecksums(t, nextDir)
	if err := Verify(nextDir, nextVersion, testSource); err != nil {
		t.Fatalf("valid next-version package setup failed: %v", err)
	}
	update := paasctlRunWithState(t, nextDir, "", false, installed.state, "update", "--yes", "--version", nextVersion, "--output", "json")
	if update.exit != 0 || update.result.Status != "success" {
		t.Errorf("next-version update did not safely retain configuration: %q", update.result.Message)
	}
	if !reflect.DeepEqual(before, mapping(update.result.Data["configuration"])) {
		t.Error("update replaced unspecified installed settings")
	}
	if stringValue(update.result.Data["installedVersion"]) != nextVersion {
		t.Error("update did not finalize the explicit target version")
	}
}

func TestPaasctlUninstallPreservesUserResourcesAndUsesDeletionPreconditions(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	installed := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if installed.exit != 0 {
		t.Fatalf("cannot exercise uninstall: real package installation rejected: %q", installed.result.Message)
	}
	protected := paasctlPreservedObjects()
	initial := append(paasctlCloneObjects(t, installed.state), protected...)
	run := paasctlRunWithState(t, dir, "", false, initial, "uninstall", "--yes", "--output", "json")
	if run.exit != 0 || run.result.Status != "success" {
		t.Errorf("supported uninstall failed: %q", run.result.Message)
	}
	deletes := 0
	for _, call := range run.calls {
		words := paasctlWords(call.Args)
		if !call.Mutation || len(words) == 0 || words[0] != "delete" {
			continue
		}
		deletes++
		if len(call.Objects) != 1 || call.Objects[0]["kind"] != "DeleteOptions" || nested(call.Objects[0], "preconditions", "uid") == nil || nested(call.Objects[0], "preconditions", "resourceVersion") == nil {
			t.Error("uninstall delete omitted exact UID/resourceVersion preconditions")
		}
	}
	if deletes == 0 {
		t.Error("uninstall did not remove any recorded resources")
	}
	for _, want := range protected {
		if got := paasctlFind(run.state, paasctlObjectID(want)); got == nil || !reflect.DeepEqual(got, want) {
			t.Errorf("uninstall changed preserved %s", paasctlObjectID(want))
		}
	}
	for _, object := range installed.state {
		if object["kind"] == "CustomResourceDefinition" || object["kind"] == "Namespace" {
			if paasctlFind(run.state, paasctlObjectID(object)) == nil {
				t.Error("uninstall deleted package CRD or namespace")
			}
			continue
		}
		if paasctlFind(run.state, paasctlObjectID(object)) != nil {
			t.Errorf("uninstall retained recorded installation component %s", paasctlObjectID(object))
		}
	}
}

func TestPaasctlRejectsForeignOwnershipAndUIDReplacement(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	installed := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if installed.exit != 0 {
		t.Fatalf("cannot exercise ownership checks: real package installation rejected: %q", installed.result.Message)
	}
	for _, defect := range []string{"foreign installation", "replaced UID", "delete UID race"} {
		t.Run(defect, func(t *testing.T) {
			objects := paasctlCloneObjects(t, installed.state)
			mode := ""
			if defect == "delete UID race" {
				mode = "delete-uid-race"
			} else {
				found := false
				for _, object := range objects {
					if object["kind"] == "Deployment" {
						if defect == "replaced UID" {
							mapping(object["metadata"])["uid"] = "synthetic-replacement-uid"
						} else {
							mapping(nested(object, "metadata", "labels"))["paas.mhmirzaei.ir/installation-id"] = "foreign-installation"
						}
						found = true
					}
				}
				if !found {
					t.Fatal("installation lacks deployment ownership target")
				}
			}
			run := paasctlRunWithState(t, dir, mode, false, objects, "uninstall", "--yes", "--output", "json")
			if run.exit == 0 || run.result.Status == "success" {
				t.Error("uninstall accepted foreign/replaced ownership")
			}
			if defect != "delete UID race" {
				for _, call := range run.calls {
					if call.Mutation {
						t.Error("known foreign identity did not stop uninstall before mutation")
					}
				}
			}
			if defect == "delete UID race" {
				retained := false
				for _, object := range run.state {
					if nested(object, "metadata", "uid") == "synthetic-replacement-uid" {
						retained = true
					}
				}
				if !retained {
					t.Error("UID race replacement was deleted or race was not exercised")
				}
			}
		})
	}
}

func TestPaasctlRetainsPartialInstallationAfterRuntimeFailure(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	run := paasctlRun(t, dir, "runtime-apply-failure", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if run.exit == 0 || run.result.Status == "success" || !regexp.MustCompile(`(?i)incomplete|partial|retain`).MatchString(run.result.Message) {
		t.Errorf("partial failure must clearly report retained changes: %q", run.result.Message)
	}
	bootstrap := false
	runtimeAttempt := false
	for _, call := range run.calls {
		if call.Mutation {
			for _, object := range call.Objects {
				if nested(object, "metadata", "labels", stageLabel) == "runtime" {
					runtimeAttempt = true
				}
			}
		}
	}
	if !runtimeAttempt {
		t.Error("test did not reach its injected runtime apply failure")
	}
	for _, object := range run.state {
		if object["kind"] == "Job" {
			bootstrap = true
		}
	}
	if !bootstrap {
		t.Error("runtime failure did not retain completed bootstrap changes")
	}
	for _, call := range run.calls {
		words := paasctlWords(call.Args)
		if call.Mutation && len(words) > 0 && words[0] == "delete" {
			t.Error("partial install failure attempted destructive rollback")
		}
	}
	status := paasctlRunWithState(t, dir, "", false, run.state, "status", "--output", "json")
	if status.exit == 0 || status.result.Status == "success" || stringValue(status.result.Data["installationState"]) != "partial" {
		t.Error("status claimed success for retained partial installation")
	}
}

func paasctlNoChanges(t *testing.T, run paasctlExecution) {
	t.Helper()
	for _, call := range run.calls {
		if call.Mutation || call.Client != "kubectl" {
			t.Error("read-only installed command attempted mutation or download")
		}
	}
}
func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
func paasctlCloneObjects(t *testing.T, objects []map[string]any) []map[string]any {
	t.Helper()
	var result []map[string]any
	if json.Unmarshal(testJSON(t, objects), &result) != nil {
		t.Fatal("cannot clone API state")
	}
	return result
}
func paasctlFind(objects []map[string]any, id string) map[string]any {
	for _, object := range objects {
		if paasctlObjectID(object) == id {
			return object
		}
	}
	return nil
}
func paasctlPreservedObjects() []map[string]any {
	var result []map[string]any
	for _, tc := range []struct{ api, kind, namespace, name string }{
		{"v1", "Namespace", "", "user-namespace"},
		{"paas.mhmirzaei.ir/v1alpha1", "Application", "user-namespace", "user-app"},
		{"apps/v1", "Deployment", "user-namespace", "user-app"},
		{"v1", "Secret", "user-namespace", "shared-source"},
	} {
		meta := map[string]any{"name": tc.name, "uid": "synthetic-user-" + tc.kind, "resourceVersion": "42"}
		if tc.namespace != "" {
			meta["namespace"] = tc.namespace
		}
		result = append(result, map[string]any{"apiVersion": tc.api, "kind": tc.kind, "metadata": meta})
	}
	return result
}
