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
	if v.SchemaVersion != 1 || v.Command != command || v.Mode != "execute" || v.Data == nil {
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
