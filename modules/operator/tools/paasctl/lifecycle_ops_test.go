package paasctl

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// opsScript resolves the selected entrypoint without depending on either the
// native default-path helper or the historical explicit-script harness.
func opsScript(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("PAASCTL_EXECUTION_SCRIPT"); p != "" {
		return p
	}
	p, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "paasctl.sh"))
	if err != nil {
		t.Fatal("cannot resolve the root CLI entrypoint")
	}
	return p
}

// opsRun executes one lifecycle command against an existing synthetic case.
func opsRun(t *testing.T, dir string, args ...string) executionRun {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("test prerequisite: Bash missing")
	}
	return executionCommand(t, dir, "", bash, append([]string{opsScript(t)}, args...)...)
}

// opsResult decodes the documented machine result for any command.
func opsResult(t *testing.T, r executionRun, command string) executionResult {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(r.stdout))
	var raw map[string]json.RawMessage
	if dec.Decode(&raw) != nil || raw == nil {
		t.Fatalf("expected exactly one JSON result; exit=%d stdout=%q stderr=%q", r.exit, r.stdout, r.stderr)
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		t.Error("machine output contains trailing bytes or another JSON value")
	}
	var v executionResult
	if json.Unmarshal([]byte(r.stdout), &v) != nil {
		t.Fatal("execution JSON violates stable field types")
	}
	wantMode := "execute"
	if command == "status" {
		wantMode = "status"
	}
	if v.SchemaVersion != 1 || v.Command != command || v.Mode != wantMode || v.Data == nil {
		t.Errorf("result has wrong schema/command/mode/data: %s %s %s", v.Command, v.Mode, r.stdout)
	}
	for _, c := range r.calls {
		if c.Exit == 96 || c.Exit == 97 {
			t.Errorf("fixture rejected unsupported/unsafe client invocation: %s %v", c.Client, c.Args)
		}
	}
	return v
}

func opsAddObject(t *testing.T, state executionObject, object executionObject) {
	t.Helper()
	meta := executionMap(object["metadata"])
	meta["uid"] = "synthetic-preserved-" + executionString(object, "kind") + "-" + executionString(meta, "name")
	meta["resourceVersion"] = "10"
	key := executionString(object, "apiVersion") + "|" + executionString(object, "kind") + "|" +
		executionString(meta, "namespace") + "|" + executionString(meta, "name")
	executionMap(state["objects"])[key] = object
}

func opsApplication(namespace string) executionObject {
	return executionObject{
		"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application",
		"metadata": executionObject{"name": "sample", "namespace": namespace},
		"spec":     executionObject{"image": "nginx:synthetic", "domain": namespace + ".test", "port": 80},
	}
}

// Default uninstall removes only receipt-recorded Operator components and the
// obsolete webhook, while preserving the CRD, Applications and namespaces.
func TestUninstallPreservesApplicationsAndRemovesOwnedComponents(t *testing.T) {
	seed := executionInstall(t, "ok")
	state := executionDecode(t, executionRead(t, filepath.Join(seed.dir, "api.json")))
	opsAddObject(t, state, executionObject{
		"apiVersion": "v1", "kind": "Namespace",
		"metadata": executionObject{"name": "apps-a", "labels": executionObject{"synthetic": "user-owned"}},
	})
	opsAddObject(t, state, opsApplication("apps-a"))
	executionWrite(t, filepath.Join(seed.dir, "api.json"), executionJSON(t, state), 0600)

	r := opsRun(t, seed.dir, "uninstall", "--yes", "--output", "json", "--timeout", "3")
	v := opsResult(t, r, "uninstall")
	if r.exit != 0 || v.Status != "success" {
		t.Fatalf("default uninstall exit=%d status=%s message=%q", r.exit, v.Status, v.Message)
	}
	if r.object("CustomResourceDefinition", "applications.paas.mhmirzaei.ir") == nil {
		t.Error("default uninstall removed the Application CRD")
	}
	if r.object("Namespace", "apps-a") == nil {
		t.Error("default uninstall removed a user namespace")
	}
	if r.object("Application", "sample") == nil {
		t.Error("default uninstall removed a preserved Application")
	}
	for _, kind := range []string{"Deployment", "Service", "ServiceAccount", "Job", "Role", "RoleBinding", "ClusterRole", "ClusterRoleBinding"} {
		for _, name := range []string{"operator", "operator-bootstrap", "operator-webhook", "operator-ingress-class"} {
			if r.object(kind, name) != nil {
				t.Errorf("default uninstall left owned %s/%s", kind, name)
			}
		}
	}
	if r.object("ValidatingWebhookConfiguration", "operator-validating-webhook") != nil {
		t.Error("default uninstall left the obsolete validating webhook")
	}
	if r.object("Secret", "operator-webhook-tls") != nil {
		t.Error("default uninstall left the owned admission Secret")
	}
	if r.object("ConfigMap", "paasctl-installation") != nil {
		t.Error("default uninstall left the installation receipt")
	}
	if !r.hasEvent("delete") {
		t.Error("default uninstall performed no preconditioned deletion")
	}
}

// Explicit Application removal deletes only the selected Application; an
// unselected Application, the CRD and namespaces survive.
func TestExplicitApplicationRemovalUsesOnlySelectedTargets(t *testing.T) {
	seed := executionInstall(t, "ok")
	state := executionDecode(t, executionRead(t, filepath.Join(seed.dir, "api.json")))
	for _, ns := range []string{"apps-a", "apps-b"} {
		opsAddObject(t, state, executionObject{
			"apiVersion": "v1", "kind": "Namespace",
			"metadata": executionObject{"name": ns},
		})
		opsAddObject(t, state, opsApplication(ns))
	}
	executionWrite(t, filepath.Join(seed.dir, "api.json"), executionJSON(t, state), 0600)

	r := opsRun(t, seed.dir, "uninstall", "--yes", "--output", "json", "--timeout", "3",
		"--remove-applications", "--application", "apps-a/sample")
	v := opsResult(t, r, "uninstall")
	if r.exit != 0 || v.Status != "success" {
		t.Fatalf("selected removal exit=%d status=%s message=%q", r.exit, v.Status, v.Message)
	}
	for _, o := range executionMap(r.state["objects"]) {
		object := executionMap(o)
		if object["kind"] != "Application" {
			continue
		}
		meta := executionMap(object["metadata"])
		if executionString(meta, "namespace") == "apps-a" {
			t.Error("selected Application was not removed")
		}
		if executionString(meta, "namespace") == "apps-b" {
			continue
		}
	}
	if r.object("Application", "sample") == nil {
		t.Error("unselected Application was removed")
	}
	if r.object("CustomResourceDefinition", "applications.paas.mhmirzaei.ir") == nil {
		t.Error("selected removal removed the CRD")
	}
	if r.object("Namespace", "apps-b") == nil {
		t.Error("selected removal removed an unrelated namespace")
	}
}

func opsReceiptState(t *testing.T, state executionObject) executionObject {
	t.Helper()
	record := executionMap(executionMap(state["objects"])["v1|ConfigMap|paas-system|paasctl-installation"])
	if record == nil {
		t.Fatal("installation receipt is missing")
	}
	raw := executionString(executionMap(record["data"]), "state")
	var receipt executionObject
	if json.Unmarshal([]byte(raw), &receipt) != nil {
		t.Fatal("installation receipt is not JSON")
	}
	return receipt
}

func opsWriteReceiptState(t *testing.T, state executionObject, receipt executionObject) {
	t.Helper()
	record := executionMap(executionMap(state["objects"])["v1|ConfigMap|paas-system|paasctl-installation"])
	executionMap(record["data"])["state"] = string(executionJSON(t, receipt))
}

// A default uninstall preserves the CRD; a following install must reuse that
// engine-owned CRD and manage the preserved Applications again (AC-9).
func TestReinstallAfterDefaultUninstallReusesPreservedCRD(t *testing.T) {
	seed := executionInstall(t, "ok")
	u := opsRun(t, seed.dir, "uninstall", "--yes", "--output", "json", "--timeout", "3")
	if uv := opsResult(t, u, "uninstall"); u.exit != 0 || uv.Status != "success" {
		t.Fatalf("uninstall exit=%d status=%s message=%q", u.exit, uv.Status, uv.Message)
	}
	if u.object("CustomResourceDefinition", "applications.paas.mhmirzaei.ir") == nil {
		t.Fatal("uninstall did not preserve the CRD")
	}
	r := opsRun(t, seed.dir, "install", "--version", executionVersion, "--ingress-class", "edge-main",
		"--yes", "--output", "json", "--timeout", "3")
	v := opsResult(t, r, "install")
	if r.exit != 0 || v.Status != "success" || v.Data["installationState"] != "installed" {
		t.Fatalf("reinstall exit=%d status=%s state=%v message=%q", r.exit, v.Status, v.Data["installationState"], v.Message)
	}
	if r.object("Deployment", "operator") == nil || r.object("ConfigMap", "paasctl-installation") == nil {
		t.Error("reinstall did not recreate the runtime and receipt")
	}
}

// A partial bootstrap can create the admission objects before recording them;
// uninstall must still remove engine-owned obsolete admission configuration.
func TestUninstallRemovesUnrecordedOwnedAdmissionObjects(t *testing.T) {
	seed := executionInstall(t, "ok")
	state := executionDecode(t, executionRead(t, filepath.Join(seed.dir, "api.json")))
	receipt := opsReceiptState(t, state)
	resources, _ := receipt["resources"].([]any)
	kept := make([]any, 0, len(resources))
	for _, raw := range resources {
		id := executionString(executionMap(raw), "id")
		if id == "admission-webhook" || id == "admission-secret" {
			continue
		}
		kept = append(kept, raw)
	}
	receipt["resources"] = kept
	opsWriteReceiptState(t, state, receipt)
	executionWrite(t, filepath.Join(seed.dir, "api.json"), executionJSON(t, state), 0600)

	r := opsRun(t, seed.dir, "uninstall", "--yes", "--output", "json", "--timeout", "3")
	if v := opsResult(t, r, "uninstall"); r.exit != 0 || v.Status != "success" {
		t.Fatalf("uninstall exit=%d status=%s message=%q", r.exit, v.Status, v.Message)
	}
	if r.object("ValidatingWebhookConfiguration", "operator-validating-webhook") != nil {
		t.Error("uninstall left an unrecorded engine-owned validating webhook")
	}
	if r.object("Secret", "operator-webhook-tls") != nil {
		t.Error("uninstall left an unrecorded engine-owned admission Secret")
	}
}

// A receipt whose operation is not complete must never be reported as an
// installed, ready installation even if the Deployment looks healthy.
func TestStatusDoesNotReportIncompleteOperationAsInstalled(t *testing.T) {
	seed := executionInstall(t, "ok")
	state := executionDecode(t, executionRead(t, filepath.Join(seed.dir, "api.json")))
	receipt := opsReceiptState(t, state)
	op := executionMap(receipt["operation"])
	op["stage"] = "admission"
	receipt["operation"] = op
	opsWriteReceiptState(t, state, receipt)
	executionWrite(t, filepath.Join(seed.dir, "api.json"), executionJSON(t, state), 0600)

	r := opsRun(t, seed.dir, "status", "--output", "json", "--timeout", "3")
	v := opsResult(t, r, "status")
	if r.exit == 0 || v.Data["installationState"] == "installed" {
		t.Errorf("incomplete operation reported as %v with exit %d", v.Data["installationState"], r.exit)
	}
}

// A persisted, interrupted update (new target, old runtime, previous Job still
// recorded) must read as partial rather than conflict or installed.
func TestStatusReportsInterruptedUpdateAsPartial(t *testing.T) {
	seed := executionInstall(t, "ok")
	state := executionDecode(t, executionRead(t, filepath.Join(seed.dir, "api.json")))
	receipt := opsReceiptState(t, state)
	target := executionMap(receipt["targetPackage"])
	target["version"] = "operator-v0.2.1"
	receipt["targetPackage"] = target
	op := executionMap(receipt["operation"])
	op["command"] = "update"
	op["stage"] = "bootstrap"
	op["jobName"] = "operator-bootstrap-" + strings.Repeat("a", 24)
	receipt["operation"] = op
	opsWriteReceiptState(t, state, receipt)
	executionWrite(t, filepath.Join(seed.dir, "api.json"), executionJSON(t, state), 0600)

	r := opsRun(t, seed.dir, "status", "--output", "json", "--timeout", "3")
	v := opsResult(t, r, "status")
	if r.exit == 0 || v.Data["installationState"] != "partial" {
		t.Errorf("interrupted update reported state=%v exit=%d message=%q", v.Data["installationState"], r.exit, v.Message)
	}
	if executionMap(v.Data["readiness"])["ready"] != false {
		t.Error("interrupted update reported readiness")
	}
}
