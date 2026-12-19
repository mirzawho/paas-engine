package paasctl

// Offline execution harness. No production flags, shared discovery fixtures, or
// existing TestPaasctlFakeClient implementation are changed.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const executionVersion = "operator-v0.2.0"
const executionSource = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
const executionImage = "ghcr.io/mirzawho/paas-engine/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const executionPrefix = "paas.mhmirzaei.ir/"
const executionContext = "synthetic-execution"

type executionObject = map[string]any
type executionCall struct {
	Client   string   `json:"client"`
	Args     []string `json:"args"`
	Stdin    string   `json:"stdin"`
	Event    string   `json:"event"`
	Mutation bool     `json:"mutation"`
	Exit     int      `json:"exit"`
}
type executionRun struct {
	exit           int
	stdout, stderr string
	calls          []executionCall
	state          executionObject
	dir            string
}
type executionResult struct {
	SchemaVersion   int               `json:"schemaVersion"`
	Command         string            `json:"command"`
	Mode            string            `json:"mode"`
	Status          string            `json:"status"`
	Context         string            `json:"context"`
	Data            executionObject   `json:"data"`
	Missing         []json.RawMessage `json:"missing"`
	Changes         []json.RawMessage `json:"changes"`
	CompletedStages []json.RawMessage `json:"completedStages"`
	FailedStage     string            `json:"failedStage"`
	Message         string            `json:"message"`
}

func executionMap(v any) executionObject {
	m, _ := v.(map[string]any)
	return m
}
func executionString(m executionObject, k string) string {
	s, _ := m[k].(string)
	return s
}
func executionJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal("cannot encode synthetic execution fixture")
	}
	return b
}
func executionWrite(t *testing.T, p string, b []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, b, mode); err != nil {
		t.Fatal("cannot write private execution fixture")
	}
}
func executionRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal("execution fixture prerequisite unavailable")
	}
	return b
}
func executionDecode(t *testing.T, b []byte) executionObject {
	t.Helper()
	var o executionObject
	if json.Unmarshal(b, &o) != nil || o == nil {
		t.Fatal("execution fixture is not a JSON object")
	}
	return o
}
func executionFixtureRoot(t *testing.T) string {
	t.Helper()
	p := os.Getenv("PAASCTL_EXECUTION_FIXTURES")
	if p == "" {
		p = filepath.Join("testdata", "lifecycle")
	}
	absolute, err := filepath.Abs(p)
	if err != nil {
		t.Fatal("cannot resolve execution testdata directory")
	}
	return absolute
}

func executionScript(t *testing.T) string {
	t.Helper()
	p := os.Getenv("PAASCTL_EXECUTION_SCRIPT")
	if p == "" {
		p = filepath.Join("..", "..", "..", "..", "paasctl.sh")
	}
	absolute, err := filepath.Abs(p)
	if err != nil {
		t.Fatal("cannot resolve root CLI entrypoint")
	}
	return absolute
}

// Immutable fixture inputs remain in testdata; every runtime case belongs to
// this test's temporary directory and is cleaned up by the Go test runner.
func executionCase(t *testing.T, mode string) string {
	t.Helper()
	root := executionFixtureRoot(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal("cannot create isolated asset directory")
	}
	for _, n := range []string{"install.json", "metadata.json", "SHA256SUMS"} {
		executionWrite(t, filepath.Join(dir, "assets", n), executionRead(t, filepath.Join(root, "package-ghcr-auth-v2", n)), 0600)
	}
	state := executionObject{"mode": mode, "rv": 100, "objects": executionObject{}}
	if mode == "foreign-resource" || mode == "legacy-installation" || mode == "partial-installation" {
		o := executionObject{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
			"metadata": executionObject{"name": "operator-bootstrap", "uid": "synthetic-foreign-uid", "resourceVersion": "100",
				"labels": executionObject{"app.kubernetes.io/managed-by": "someone-else"}}}
		if mode == "legacy-installation" {
			o = executionObject{"apiVersion": "apps/v1", "kind": "Deployment",
				"metadata": executionObject{"name": "operator", "namespace": "paas-system", "uid": "synthetic-legacy-uid",
					"resourceVersion": "100", "labels": executionObject{"app.kubernetes.io/managed-by": "paas-engine"}},
				"spec": executionObject{"template": executionObject{"spec": executionObject{"containers": []any{executionObject{
					"name": "operator", "image": "ghcr.io/mirzawho/paas-engine/operator:operator-v0.1.0"}}}}}}
		}
		if mode == "partial-installation" {
			o = executionObject{"apiVersion": "v1", "kind": "ServiceAccount",
				"metadata": executionObject{"name": "operator-bootstrap", "namespace": "paas-system",
					"uid": "synthetic-orphan-uid", "resourceVersion": "100",
					"labels": executionObject{"app.kubernetes.io/managed-by": "paas-engine",
						executionPrefix + "install-stage":   "bootstrap",
						executionPrefix + "installation-id": "synthetic-unrecorded"}}}
		}
		m := executionMap(o["metadata"])
		k := fmt.Sprintf("%s|%s|%s|%s", o["apiVersion"], o["kind"], executionString(m, "namespace"), m["name"])
		executionMap(state["objects"])[k] = o
	}
	executionWrite(t, filepath.Join(dir, "api.json"), executionJSON(t, state), 0600)
	executionWrite(t, filepath.Join(dir, "case.json"), executionJSON(t, executionObject{"test": t.Name(), "mode": mode}), 0600)
	executionCorruptAssets(t, dir, mode)
	bin := filepath.Join(dir, "bin")
	if os.Mkdir(bin, 0700) != nil {
		t.Fatal("cannot create isolated client PATH")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("test prerequisite: Python 3 is unavailable")
	}
	// No inherited PATH: real clients and Go/Python installer execution are not
	// reachable. Python is only the interpreter of this test-owned wrapper.
	for _, client := range []string{"kubectl", "curl", "wget", "helm", "docker", "podman", "git", "go", "python", "python3"} {
		body := fmt.Sprintf("#!/bin/sh\nexec %q %q %q \"$@\"\n", python, filepath.Join(root, "fake_client.py"), client)
		executionWrite(t, filepath.Join(bin, client), []byte(body), 0700)
	}
	for _, tool := range []string{"bash", "sh", "jq", "cat", "mktemp", "rm", "rmdir", "mkdir", "sha256sum", "shasum",
		"openssl", "date", "base64", "tr", "sed", "awk", "grep", "cut", "head", "tail", "wc", "sort", "cmp",
		"cp", "mv", "chmod", "sleep", "dirname", "basename", "env", "readlink", "find", "xargs", "uname", "tee", "touch"} {
		if p, err := exec.LookPath(tool); err == nil {
			if os.Symlink(p, filepath.Join(bin, tool)) != nil {
				t.Fatal("cannot expose approved local shell utility")
			}
		}
	}
	executionWrite(t, filepath.Join(dir, "kubeconfig"), []byte("apiVersion: v1\nkind: Config\ncontexts: []\n"), 0600)
	return dir
}

func executionCorruptAssets(t *testing.T, dir, mode string) {
	t.Helper()
	asset := func(n string) string { return filepath.Join(dir, "assets", n) }
	if mode == "bad-checksum" {
		executionWrite(t, asset("install.json"), append(executionRead(t, asset("install.json")), ' '), 0600)
		return
	}
	if !strings.HasPrefix(mode, "package-") {
		return
	}
	list := executionDecode(t, executionRead(t, asset("install.json")))
	meta := executionDecode(t, executionRead(t, asset("metadata.json")))
	items := list["items"].([]any)
	switch mode {
	case "package-mixed-version":
		meta["version"] = "operator-v0.2.1"
	case "package-mixed-source":
		meta["sourceRevision"] = strings.Repeat("c", 40)
	case "package-platform":
		meta["platform"] = "linux/amd64"
	case "package-kubernetes":
		meta["kubernetesMinor"] = "1.36"
	case "package-scope":
		meta["scope"] = "namespace-list"
	case "package-unknown-catalogue":
		res := meta["resources"].([]any)
		res = append(res, executionObject{"id": "unexpected-account", "apiVersion": "v1", "kind": "ServiceAccount",
			"namespace": "paas-system", "name": "unexpected", "stage": "bootstrap", "origin": "manifest", "condition": "always", "retain": false})
		meta["resources"] = res
		list["items"] = append(items, executionObject{"apiVersion": "v1", "kind": "ServiceAccount",
			"metadata": executionObject{"name": "unexpected", "namespace": "paas-system"}})
	case "package-misstaged":
		for _, r := range meta["resources"].([]any) {
			m := executionMap(r)
			if m["id"] == "operator-deployment" {
				m["stage"] = "bootstrap"
			}
		}
	default:
		for _, v := range items {
			o := executionMap(v)
			if o["kind"] != "Deployment" {
				continue
			}
			spec := executionMap(executionMap(executionMap(o["spec"])["template"])["spec"])
			c := executionMap(spec["containers"].([]any)[0])
			switch mode {
			case "package-mutable-image":
				c["image"] = "ghcr.io/mirzawho/paas-engine/operator:latest"
			case "package-mixed-image":
				c["image"] = "ghcr.io/mirzawho/paas-engine/operator@sha256:" + strings.Repeat("c", 64)
			case "package-inconsistent-flags":
				c["args"] = append(c["args"].([]any), "--network-mode=http")
			default:
				t.Fatal("unknown package corruption fixture")
			}
		}
	}
	executionWrite(t, asset("install.json"), executionJSON(t, list), 0600)
	executionWrite(t, asset("metadata.json"), executionJSON(t, meta), 0600)
	// Recompute valid hashes to ensure semantic negatives cannot pass by merely
	// detecting byte corruption. These are altered inputs, not expected outputs.
	var sums strings.Builder
	for _, n := range []string{"install.json", "metadata.json"} {
		hash := sha256.Sum256(executionRead(t, asset(n)))
		fmt.Fprintf(&sums, "%x  %s\n", hash, n)
	}
	executionWrite(t, asset("SHA256SUMS"), []byte(sums.String()), 0600)
}

func executionCommand(t *testing.T, dir, input, program string, args ...string) executionRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + filepath.Join(dir, "bin"), "HOME=" + dir, "TMPDIR=" + dir,
		"LC_ALL=C", "TERM=dumb", "NO_COLOR=1", "KUBECONFIG=" + filepath.Join(dir, "kubeconfig"), "EXECUTION_CASE=" + dir}
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = time.Second
	var out, errout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errout
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("test process exceeded safety deadline; not behavioral RED")
	}
	r := executionRun{stdout: out.String(), stderr: errout.String(), dir: dir}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal("test prerequisite: cannot start isolated command")
		}
		r.exit = exit.ExitCode()
	}
	log, err := os.Open(filepath.Join(dir, "calls.jsonl"))
	if err == nil {
		defer log.Close()
		dec := json.NewDecoder(log)
		for {
			var c executionCall
			if err := dec.Decode(&c); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal("test recorder produced invalid JSON")
			}
			r.calls = append(r.calls, c)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal("cannot read execution recorder")
	}
	r.state = executionDecode(t, executionRead(t, filepath.Join(dir, "api.json")))
	return r
}

func executionInstall(t *testing.T, mode string, extra ...string) executionRun {
	t.Helper()
	dir := executionCase(t, mode)
	script := executionScript(t)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("test prerequisite: Bash missing")
	}
	args := []string{script, "install", "--version", executionVersion, "--ingress-class", "edge-main",
		"--yes", "--output", "json", "--timeout", "3"}
	r := executionCommand(t, dir, "", bash, append(args, extra...)...)
	// No sensitive outputs exist in these fixtures. Retain exact synthetic bytes.
	executionWrite(t, filepath.Join(dir, "stdout.json"), []byte(r.stdout), 0600)
	executionWrite(t, filepath.Join(dir, "stderr.txt"), []byte(r.stderr), 0600)
	executionWrite(t, filepath.Join(dir, "result.json"), executionJSON(t, executionObject{"exit": r.exit}), 0600)
	return r
}

func (r executionRun) result(t *testing.T) executionResult {
	t.Helper()
	credentialHash := sha256.Sum256([]byte("private synthetic registry test credential, never evidence"))
	if strings.Contains(r.stdout+r.stderr, hex.EncodeToString(credentialHash[:])) {
		t.Fatal("registry credential was exposed in CLI output")
	}
	if strings.ContainsRune(r.stdout+r.stderr, '\x1b') {
		t.Error("machine output contains ANSI")
	}
	dec := json.NewDecoder(strings.NewReader(r.stdout))
	var raw map[string]json.RawMessage
	if dec.Decode(&raw) != nil || raw == nil {
		t.Fatalf("expected exactly one JSON result; exit=%d stdout=%q stderr=%q", r.exit, r.stdout, r.stderr)
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		t.Error("machine output contains trailing bytes or another JSON value")
	}
	for _, k := range []string{"schemaVersion", "command", "mode", "status", "context", "data", "missing", "changes", "completedStages", "failedStage", "message"} {
		if v, ok := raw[k]; !ok || string(v) == "null" {
			t.Errorf("required stable schema field %s is missing/null", k)
		}
	}
	var v executionResult
	if json.Unmarshal([]byte(r.stdout), &v) != nil {
		t.Fatal("execution JSON violates stable field types")
	}
	if v.SchemaVersion != 1 || v.Command != "install" || v.Mode != "execute" || v.Data == nil {
		t.Error("execution result has wrong schema/command/mode/data")
	}
	if len(r.calls) > 1 && v.Context != executionContext {
		t.Error("result omits actual pinned synthetic context")
	}
	for _, c := range r.calls {
		if c.Exit == 96 || c.Exit == 97 {
			t.Errorf("fixture rejected unsupported/unsafe client invocation: %s %v", c.Client, c.Args)
		}
	}
	return v
}

func (r executionRun) mutations() []executionCall {
	var out []executionCall
	for _, c := range r.calls {
		if c.Mutation {
			out = append(out, c)
		}
	}
	return out
}
func (r executionRun) hasEvent(event string) bool {
	for _, c := range r.calls {
		if c.Event == event {
			return true
		}
	}
	return false
}
func executionItems(t *testing.T, c executionCall) []executionObject {
	t.Helper()
	if c.Stdin == "" {
		return nil
	}
	o := executionDecode(t, []byte(c.Stdin))
	if o["kind"] != "List" {
		return []executionObject{o}
	}
	var out []executionObject
	for _, v := range o["items"].([]any) {
		out = append(out, executionMap(v))
	}
	return out
}
func (r executionRun) object(kind, name string) executionObject {
	for _, v := range executionMap(r.state["objects"]) {
		o := executionMap(v)
		if o["kind"] == kind && executionMap(o["metadata"])["name"] == name {
			return o
		}
	}
	return nil
}
func executionReceipt(t *testing.T, o executionObject) executionObject {
	t.Helper()
	return executionDecode(t, []byte(executionString(executionMap(o["data"]), "state")))
}
func executionFlags(t *testing.T, values []any) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i := 0; i < len(values); i++ {
		a, _ := values[i].(string)
		if !strings.HasPrefix(a, "--") {
			continue
		}
		k, v, eq := strings.Cut(a, "=")
		if !eq && i+1 < len(values) {
			next, _ := values[i+1].(string)
			if !strings.HasPrefix(next, "--") {
				v = next
				i++
			}
		}
		if _, ok := out[k]; ok {
			t.Errorf("workload contains duplicate flag %s", k)
		}
		out[k] = v
	}
	return out
}

// Optional historical replay protection only. Ordinary repository tests run the
// current root entrypoint without an environment variable or hardcoded hash.
func executionAssertSnapshot(t *testing.T) {
	t.Helper()
	expected := os.Getenv("PAASCTL_EXECUTION_SHA256")
	if expected == "" {
		return
	}
	hash := sha256.Sum256(executionRead(t, executionScript(t)))
	if hex.EncodeToString(hash[:]) != expected {
		t.Fatal("test prerequisite: selected script changed during execution")
	}
}

// Run the model's unchanged behavioral assertions automatically in ordinary Go
// tests. Missing prerequisites are failures, never environment-dependent skips.
func TestExecutionModelSelfCheck(t *testing.T) {
	root, cases := executionFixtureRoot(t), t.TempDir()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("test prerequisite: Python 3 is unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, filepath.Join(root, "model_selftest.py"), "--case-root", cases)
	cmd.Dir = cases
	// Do not inherit PYTHONOPTIMIZE or operational credentials. Python is only
	// the interpreter of this synthetic test model, not an installer hook.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "PYTHONUTF8=1", "PYTHONDONTWRITEBYTECODE=1"}
	cmd.WaitDelay = time.Second
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("fake-client self-check exceeded its safety deadline")
	}
	if err != nil {
		t.Fatal("fake-client self-check assertions failed; no product result is inferred")
	}
	want := "PASS fake-client self-check: 3 staged API + 3 registry-error simulations; 132 invocations recorded; no network/cluster"
	if strings.TrimSpace(string(output)) != want {
		t.Fatal("fake-client self-check did not complete all 132 modeled calls")
	}
	wantEvents := map[string][]string{
		"ok": {"current-context", "registry-challenge", "registry-token-issued", "secret-metadata-read",
			"wait:Job", "wait:CustomResourceDefinition", "wait:Deployment", "admission-accepted"},
		"admission-unavailable": {"current-context", "registry-token-issued", "secret-metadata-read",
			"wait:Job", "wait:CustomResourceDefinition", "wait:Deployment", "admission-failed"},
		"webhook-ignore": {"current-context", "registry-token-issued", "secret-metadata-read",
			"wait:Job", "wait:CustomResourceDefinition", "wait:Deployment", "admission-fail-open"},
		"registry-auth-failure":    {"registry-challenge", "registry-token-failed"},
		"registry-network-failure": {"registry-network-failed"},
		"image-unavailable":        {"registry-challenge", "registry-token-issued", "image-unavailable"},
	}
	entries, err := os.ReadDir(cases)
	if err != nil {
		t.Fatal("cannot inspect self-check callback evidence")
	}
	seen, total := map[string]bool{}, 0
	for _, entry := range entries {
		if !entry.IsDir() {
			t.Fatal("unexpected self-check case artifact")
		}
		dir := filepath.Join(cases, entry.Name())
		state := executionDecode(t, executionRead(t, filepath.Join(dir, "api.json")))
		mode := executionString(state, "mode")
		expected, known := wantEvents[mode]
		if !known || seen[mode] {
			t.Fatal("self-check did not exercise six distinct expected scenarios")
		}
		seen[mode] = true
		events := map[string]bool{}
		decoder := json.NewDecoder(bytes.NewReader(executionRead(t, filepath.Join(dir, "calls.jsonl"))))
		for {
			var call executionCall
			if err := decoder.Decode(&call); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal("self-check callback evidence is malformed")
			}
			total++
			events[call.Event] = true
			if call.Event == "fixture-error" {
				t.Fatal("self-check encountered an unhandled model error")
			}
		}
		for _, event := range expected {
			if !events[event] {
				t.Errorf("model scenario %s did not reach callback %s", mode, event)
			}
		}
	}
	if len(seen) != len(wantEvents) || total != 132 {
		t.Fatal("self-check recorder did not retain all six scenarios and 132 calls")
	}
	t.Log(want)
}
