package paasctl

import (
	"bytes"
	"context"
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

const syntheticContext = "synthetic-local"

type scenario struct {
	context, ingress, installation string
	forbiddenKind                  string
}

type clientCall struct {
	Client string   `json:"client"`
	Args   []string `json:"args"`
}

type cliRun struct {
	stdout, stderr string
	exit           int
	calls          []clientCall
}

type cliResult struct {
	SchemaVersion   int                        `json:"schemaVersion"`
	Command         string                     `json:"command"`
	Mode            string                     `json:"mode"`
	Status          string                     `json:"status"`
	Context         string                     `json:"context"`
	Data            map[string]json.RawMessage `json:"data"`
	Missing         []string                   `json:"missing"`
	Changes         []json.RawMessage          `json:"changes"`
	CompletedStages []json.RawMessage          `json:"completedStages"`
	FailedStage     string                     `json:"failedStage"`
	Message         string                     `json:"message"`
}

func runCLI(t *testing.T, fixture scenario, args ...string) cliRun {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("test prerequisite: Bash is unavailable")
	}
	script, err := filepath.Abs("../../../../paasctl.sh")
	if err != nil {
		t.Fatal("cannot locate repository entrypoint")
	}
	if info, err := os.Stat(script); err != nil || info.IsDir() {
		t.Fatal("test prerequisite: root paasctl.sh entrypoint is missing")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("cannot locate fake client helper executable")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "operations.jsonl")
	// The helper is the same Go test executable, not a mock of the CLI itself.
	// Record even forbidden operations before rejecting them.
	for _, client := range []string{"kubectl", "curl", "wget", "helm", "docker", "git"} {
		wrapper := "#!/bin/sh\nexec \"$PAASCTL_TEST_EXECUTABLE\" -test.run='^TestPaasctlFakeClient$' -- " + client + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(dir, client), []byte(wrapper), 0700); err != nil {
			t.Fatal("cannot create fake client wrapper")
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "kubeconfig"), []byte("apiVersion: v1\nkind: Config\ncontexts: []\n"), 0600); err != nil {
		t.Fatal("cannot create synthetic kubeconfig")
	}
	// Closed stdin and a finite deadline expose accidental interactive prompting.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bash, append([]string{script}, args...)...)
	cmd.Env = []string{
		"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + dir, "TMPDIR=" + dir, "LC_ALL=C", "TERM=dumb", "NO_COLOR=1",
		"KUBECONFIG=" + filepath.Join(dir, "kubeconfig"),
		"PAASCTL_TEST_HELPER=1", "PAASCTL_TEST_EXECUTABLE=" + executable,
		"PAASCTL_TEST_LOG=" + logPath, "PAASCTL_TEST_CONTEXT=" + fixture.context,
		"PAASCTL_TEST_INGRESS=" + fixture.ingress, "PAASCTL_TEST_INSTALLATION=" + fixture.installation,
		"PAASCTL_TEST_FORBIDDEN_KIND=" + fixture.forbiddenKind,
	}
	cmd.Stdin = strings.NewReader("")
	// Bound pipe-draining as well if an implementation starts a child that hangs.
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("CLI did not finish within 5 seconds with closed stdin")
	}
	run := cliRun{stdout: stdout.String(), stderr: stderr.String()}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal("test prerequisite: could not execute Bash entrypoint")
		}
		run.exit = exit.ExitCode()
	}
	log, err := os.Open(logPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal("cannot read fake client operation log")
	}
	if err == nil {
		defer log.Close()
		decoder := json.NewDecoder(log)
		for {
			var call clientCall
			if err := decoder.Decode(&call); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal("fake client operation log is malformed")
			}
			run.calls = append(run.calls, call)
		}
	}
	return run
}

func (run cliRun) wantExit(t *testing.T, want int) {
	t.Helper()
	if run.exit != want {
		t.Errorf("exit = %d, want %d; stdout=%q stderr=%q", run.exit, want, run.stdout, run.stderr)
	}
}

func (run cliRun) assertReadOnly(t *testing.T) {
	t.Helper()
	for _, call := range run.calls {
		if call.Client != "kubectl" {
			t.Errorf("read-only CLI attempted external client operation: %s %v", call.Client, call.Args)
			continue
		}
		args := kubectlWords(call.Args)
		allowed := len(args) > 0 && (args[0] == "get" || args[0] == "version" ||
			args[0] == "cluster-info" || (args[0] == "auth" && len(args) > 1 && args[1] == "can-i") ||
			(args[0] == "config" && len(args) > 1 && (args[1] == "current-context" || args[1] == "view" || args[1] == "get-contexts")))
		if !allowed {
			t.Errorf("read-only CLI attempted a mutating/unsupported operation: kubectl %v", call.Args)
		}
	}
}

func (run cliRun) assertPinnedContext(t *testing.T, needSubsequent bool) {
	t.Helper()
	var calls []clientCall
	for _, call := range run.calls {
		if call.Client == "kubectl" {
			calls = append(calls, call)
		}
	}
	if len(calls) == 0 {
		t.Error("discovery did not query current context")
		return
	}
	first := kubectlWords(calls[0].Args)
	if len(first) != 2 || first[0] != "config" || first[1] != "current-context" {
		t.Errorf("first Kubernetes operation = %v, want config current-context", calls[0].Args)
	}
	if needSubsequent && len(calls) < 2 {
		t.Error("discovery stopped without querying selected context")
	}
	if !needSubsequent && len(calls) != 1 {
		t.Errorf("missing-context discovery attempted subsequent calls: %v", calls[1:])
	}
	for _, call := range calls[1:] {
		if flagValue(call.Args, "--context") != syntheticContext {
			t.Errorf("subsequent query is not explicitly context-pinned: %v", call.Args)
		}
	}
}

func (run cliRun) result(t *testing.T, command, mode string) cliResult {
	t.Helper()
	if strings.ContainsRune(run.stdout+run.stderr, '\x1b') {
		t.Error("machine output contains ANSI bytes")
	}
	var raw map[string]json.RawMessage
	decoder := json.NewDecoder(strings.NewReader(run.stdout))
	if err := decoder.Decode(&raw); err != nil || raw == nil {
		t.Fatalf("stdout must be exactly one JSON object; stdout=%q stderr=%q", run.stdout, run.stderr)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatal("machine stdout contains trailing content or multiple JSON values")
	}
	var result cliResult
	if err := json.Unmarshal([]byte(run.stdout), &result); err != nil {
		t.Fatalf("machine result does not match stable schema: %v", err)
	}
	for _, field := range []string{"schemaVersion", "command", "mode", "status", "context", "data", "missing", "changes", "completedStages", "failedStage", "message"} {
		value, ok := raw[field]
		if !ok || string(value) == "null" {
			t.Errorf("stable schema field %q is absent/null", field)
		}
	}
	if result.SchemaVersion != 1 || result.Command != command || result.Mode != mode {
		t.Errorf("result identity = schema %d command %q mode %q, want 1 %q %q", result.SchemaVersion, result.Command, result.Mode, command, mode)
	}
	if result.Status != "success" && result.Status != "incomplete" && result.Status != "error" {
		t.Errorf("unknown result status %q", result.Status)
	}
	if result.Data == nil {
		t.Error("data must be an object")
	}
	if result.Context != "" && result.Context != syntheticContext {
		t.Errorf("context = %q, want discovered synthetic context", result.Context)
	}
	kubernetesCalls := 0
	for _, call := range run.calls {
		if call.Client == "kubectl" {
			kubernetesCalls++
		}
	}
	if kubernetesCalls > 1 && result.Context != syntheticContext {
		t.Error("result omits the context used by discovery queries")
	}
	if result.Status == "success" && len(result.Missing) != 0 {
		t.Errorf("success result still has missing inputs: %v", result.Missing)
	}
	if result.Status != "success" && strings.TrimSpace(result.Message) == "" {
		t.Error("error/incomplete result must explain the outcome")
	}
	return result
}

// TestPaasctlFakeClient is invoked only by the PATH wrappers in a separate process.
func TestPaasctlFakeClient(t *testing.T) {
	if os.Getenv("PAASCTL_TEST_HELPER") != "1" {
		return
	}
	separator := -1
	for i, arg := range os.Args {
		if arg == "--" {
			separator = i
			break
		}
	}
	if separator < 0 || separator+1 >= len(os.Args) {
		os.Exit(98)
	}
	call := clientCall{Client: os.Args[separator+1], Args: os.Args[separator+2:]}
	log, err := os.OpenFile(os.Getenv("PAASCTL_TEST_LOG"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil || json.NewEncoder(log).Encode(call) != nil {
		os.Exit(98)
	}
	_ = log.Close()
	if call.Client != "kubectl" {
		fmt.Fprintln(os.Stderr, "fake client rejects download or external operation")
		os.Exit(97)
	}
	os.Exit(fakeKubectl(call.Args))
}

// Exercise the recorder independently: the minimal CLI baseline makes no client
// calls, so its RED alone cannot prove that the fake-client path works.
func TestPaasctlFakeClientRecorder(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("cannot locate test executable")
	}
	for _, tc := range []struct {
		name, client, ingress, installation string
		args                                []string
		exit                                int
		want                                string
	}{
		{"current-context", "kubectl", "one", "absent", []string{"config", "current-context"}, 0, syntheticContext},
		{"list-classes", "kubectl", "many", "absent", []string{"--context=" + syntheticContext, "get", "ingressclasses.networking.k8s.io", "-o", "json"}, 0, "edge-other"},
		{"named-deployment", "kubectl", "one", "installed", []string{"get", "deploy/operator", "-n", "paas-system", "--context", syntheticContext, "-o=json"}, 0, "operator-v1.2.3"},
		{"combined-resources", "kubectl", "one", "partial", []string{"get", "deploy,cm", "--context", syntheticContext, "-n", "paas-system", "-o", "json"}, 0, "paasctl-installation"},
		{"read-forbidden", "kubectl", "forbidden", "absent", []string{"get", "ingressclasses", "--context", syntheticContext, "-o", "json"}, 1, "Forbidden"},
		{"mutation-rejected-and-recorded", "kubectl", "one", "absent", []string{"apply", "-f", "synthetic.yaml"}, 96, "unsupported"},
		{"download-rejected-and-recorded", "curl", "one", "absent", []string{"https://example.invalid/package"}, 97, "rejects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "operations.jsonl")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			args := append([]string{"-test.run=^TestPaasctlFakeClient$", "--", tc.client}, tc.args...)
			cmd := exec.CommandContext(ctx, executable, args...)
			cmd.Env = []string{
				"PAASCTL_TEST_HELPER=1", "PAASCTL_TEST_LOG=" + logPath,
				"PAASCTL_TEST_INGRESS=" + tc.ingress, "PAASCTL_TEST_INSTALLATION=" + tc.installation,
			}
			output, err := cmd.CombinedOutput()
			exit := 0
			if err != nil {
				var status *exec.ExitError
				if !errors.As(err, &status) {
					t.Fatal("could not run client helper")
				}
				exit = status.ExitCode()
			}
			if exit != tc.exit || !strings.Contains(string(output), tc.want) {
				t.Errorf("fake response: exit=%d output=%q, want exit=%d and %q", exit, output, tc.exit, tc.want)
			}
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal("helper did not record attempted operation")
			}
			var call clientCall
			if err := json.Unmarshal(log, &call); err != nil || call.Client != tc.client || mustJSON(call.Args) != mustJSON(tc.args) {
				t.Errorf("recorded operation does not preserve exact client/arguments: %s", log)
			}
		})
	}
}

func flagValue(args []string, flag string) string {
	for i, arg := range args {
		if strings.HasPrefix(arg, flag+"=") {
			return strings.TrimPrefix(arg, flag+"=")
		}
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Ignore placement/spelling of ordinary kubectl options, not the queried resources.
func kubectlWords(args []string) []string {
	var words []string
	valueFlags := map[string]bool{
		"--context": true, "-n": true, "--namespace": true, "-o": true, "--output": true,
		"-l": true, "--selector": true, "--field-selector": true, "--request-timeout": true,
		"--kubeconfig": true, "--timeout": true,
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if valueFlags[arg] {
			i++
		} else if !strings.HasPrefix(arg, "-") {
			words = append(words, arg)
		}
	}
	return words
}

func fakeKubectl(args []string) int {
	words := kubectlWords(args)
	if len(words) == 2 && words[0] == "config" && words[1] == "current-context" {
		if os.Getenv("PAASCTL_TEST_CONTEXT") == "missing" {
			fmt.Fprintln(os.Stderr, "error: current-context is not set")
			return 1
		}
		fmt.Println(syntheticContext)
		return 0
	}
	if os.Getenv("PAASCTL_TEST_CONTEXT") == "invalid" {
		fmt.Fprintln(os.Stderr, "error: invalid context synthetic-local: context does not exist")
		return 1
	}
	if len(words) == 0 {
		return fakeUnsupported(args)
	}
	switch words[0] {
	case "version":
		fmt.Println(`{"clientVersion":{"gitVersion":"v1.36.0"},"serverVersion":{"gitVersion":"v1.36.0"}}`)
		return 0
	case "cluster-info":
		fmt.Println("Synthetic Kubernetes control plane")
		return 0
	case "auth":
		if len(words) > 1 && words[1] == "can-i" {
			fmt.Println("yes")
			return 0
		}
	case "config":
		if len(words) > 1 && words[1] == "view" {
			fmt.Println(`{"apiVersion":"v1","kind":"Config","current-context":"synthetic-local","contexts":[{"name":"synthetic-local","context":{"cluster":"synthetic","user":"synthetic"}}]}`)
			return 0
		}
	case "get":
		return fakeGet(args, words[1:])
	}
	return fakeUnsupported(args)
}

func fakeUnsupported(args []string) int {
	fmt.Fprintf(os.Stderr, "fake kubectl rejects unsupported operation: %v\n", args)
	return 96
}
