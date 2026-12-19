package paasctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The Python standard library provides a real controlling PTY, without a new Go
// dependency. Input is sent only after the expected question is observed. Echo
// is disabled so responses cannot accidentally satisfy transcript assertions.
const humanPTYDriver = `
import errno, fcntl, json, os, pty, re, select, signal, struct, sys, termios, time
spec = json.load(sys.stdin)
pid, fd = pty.fork()
if pid == 0:
    attrs = termios.tcgetattr(0)
    attrs[3] &= ~termios.ECHO
    termios.tcsetattr(0, termios.TCSANOW, attrs)
    fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
    os.execvpe(spec["command"][0], spec["command"], os.environ)
raw, chunks, offset, step, status = b"", [], 0, 0, None
eof, timed_out = False, False
deadline = time.monotonic() + 7
try:
    while True:
        text = raw.decode("utf-8", "replace").replace("\r\n", "\n")
        if step < len(spec["steps"]) and re.search(spec["steps"][step]["expect"], text[offset:]):
            chunks.append(text[offset:])
            offset = len(text)
            os.write(fd, spec["steps"][step]["send"].encode("utf-8"))
            step += 1
        if status is None:
            waited, value = os.waitpid(pid, os.WNOHANG)
            if waited:
                status = value
        if eof and status is not None:
            break
        if time.monotonic() >= deadline:
            timed_out = True
            break
        ready, _, _ = select.select([] if eof else [fd], [], [], 0.03)
        if ready:
            try:
                data = os.read(fd, 65536)
                if data:
                    raw += data
                else:
                    eof = True
            except OSError as error:
                if error.errno == errno.EIO:
                    eof = True
                else:
                    raise
finally:
    # Kill the entire PTY process group, including accidental hanging children.
    try:
        os.killpg(pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    if status is None:
        _, status = os.waitpid(pid, 0)
    os.close(fd)
exit_code = os.WEXITSTATUS(status) if os.WIFEXITED(status) else 128 + os.WTERMSIG(status)
json.dump({"text": raw.decode("utf-8", "replace").replace("\r\n", "\n"),
           "chunks": chunks, "answered": step, "exit": exit_code, "timedOut": timed_out}, sys.stdout)
`

type humanStep struct {
	Expect string `json:"expect"`
	Send   string `json:"send"`
}

type humanPTYRun struct {
	Text     string   `json:"text"`
	Chunks   []string `json:"chunks"`
	Answered int      `json:"answered"`
	Exit     int      `json:"exit"`
	TimedOut bool     `json:"timedOut"`
	calls    []clientCall
}

func runHumanPTY(t *testing.T, fixture scenario, steps []humanStep, env map[string]string, args ...string) humanPTYRun {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("PTY prerequisite: Bash unavailable")
	}
	script, err := filepath.Abs("../../../../paasctl.sh")
	if err != nil {
		t.Fatal("PTY prerequisite: cannot locate entrypoint")
	}
	return runHumanPTYCommand(t, fixture, steps, env, []string{bash, script}, args...)
}

func runHumanPTYCommand(t *testing.T, fixture scenario, steps []humanStep, env map[string]string, command []string, args ...string) humanPTYRun {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("PTY prerequisite: Python 3 unavailable")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("cannot locate existing fake-client test executable")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "operations.jsonl")
	// Reuse exactly TestPaasctlFakeClient and its scenario contract. Never launch
	// the real Kubernetes, download, image, or source-control clients.
	for _, name := range []string{"kubectl", "curl", "wget", "helm", "docker", "git"} {
		wrapper := "#!/bin/sh\nexec \"$PAASCTL_TEST_EXECUTABLE\" -test.run='^TestPaasctlFakeClient$' -- " + name + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(wrapper), 0700); err != nil {
			t.Fatal("cannot create PTY fake-client wrapper")
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "kubeconfig"), []byte("apiVersion: v1\nkind: Config\ncontexts: []\n"), 0600); err != nil {
		t.Fatal("cannot create PTY synthetic kubeconfig")
	}
	if steps == nil {
		steps = []humanStep{}
	}
	spec, err := json.Marshal(map[string]any{"command": append(command, args...), "steps": steps})
	if err != nil {
		t.Fatal("cannot encode PTY test conversation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", humanPTYDriver)
	cmd.Env = []string{
		"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + dir, "TMPDIR=" + dir, "LC_ALL=C", "TERM=xterm-256color",
		"PYTHONUTF8=1", "KUBECONFIG=" + filepath.Join(dir, "kubeconfig"),
		"PAASCTL_TEST_HELPER=1", "PAASCTL_TEST_EXECUTABLE=" + executable,
		"PAASCTL_TEST_LOG=" + logPath, "PAASCTL_TEST_CONTEXT=" + fixture.context,
		"PAASCTL_TEST_INGRESS=" + fixture.ingress, "PAASCTL_TEST_INSTALLATION=" + fixture.installation,
		"PAASCTL_TEST_FORBIDDEN_KIND=" + fixture.forbiddenKind,
	}
	for key, value := range env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Stdin = bytes.NewReader(spec)
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			t.Fatal("PTY driver exceeded its outer 10-second safety deadline")
		}
		t.Fatalf("PTY driver failed before returning a conversation: %s", stderr.String())
	}
	var run humanPTYRun
	if err := json.Unmarshal(stdout.Bytes(), &run); err != nil {
		t.Fatal("PTY driver returned malformed conversation data")
	}
	file, err := os.Open(logPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cannot read PTY fake-client recorder")
	}
	if err == nil {
		defer file.Close()
		decoder := json.NewDecoder(file)
		for {
			var call clientCall
			if err := decoder.Decode(&call); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal("PTY fake-client recorder contains malformed data")
			}
			run.calls = append(run.calls, call)
		}
	}
	return run
}

// Match question semantics, not fixed prose or layout. A line ending in a
// question/input delimiter is required, so JSON configuration keys and ordinary
// "missing version" diagnostics cannot masquerade as interactive prompts.
const (
	humanVersionQuestion  = `(?im)^[^\n{}]*(?:target[ -]+version|version)[^\n{}]*[?:>][ \t]*$`
	humanClassQuestion    = `(?im)^[^\n{}]*(?:ingress.?class|ingress class)[^\n{}]*[?:>][ \t]*$`
	humanNetworkQuestion  = `(?im)^[^\n{}]*(?:network|network mode)[^\n{}]*[?:>][ \t]*$`
	humanHTTPQuestion     = `(?im)^[^\n{}]*(?:http entrypoint|http-entrypoint|httpentrypoint)[^\n{}]*[?:>][ \t]*$`
	humanHTTPSQuestion    = `(?im)^[^\n{}]*(?:https entrypoint|https-entrypoint|httpsentrypoint)[^\n{}]*[?:>][ \t]*$`
	humanResolverQuestion = `(?im)^[^\n{}]*(?:resolver)[^\n{}]*[?:>][ \t]*$`
	humanConfirmQuestion  = `(?im)^[^\n{}]*(?:confirm|proceed|continue|y/n|yes/no|y/N)[^\n{}]*[?:>][ \t]*$`
	// Numbered menus may end in an ordinary "Choice:" prompt instead of
	// repeating the menu heading. Semantic assertions inspect the menu text.
	humanClassInput   = `(?im)^[^\n{}]*(?:ingress.?class|ingress class|choice|choose|select)[^\n{}]*[?:>][ \t]*$`
	humanNetworkInput = `(?im)^[^\n{}]*(?:network|choice|choose|select)[^\n{}]*[?:>][ \t]*$`
)

var humanSGR = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func humanPlain(text string) string { return humanSGR.ReplaceAllString(text, "") }

func (run humanPTYRun) conversation(t *testing.T, steps int, exit int) bool {
	t.Helper()
	t.Logf("PTY result: exit=%d answered=%d/%d timedOut=%t", run.Exit, run.Answered, steps, run.TimedOut)
	if run.TimedOut {
		t.Error("interactive CLI exceeded the PTY's 7-second deadline")
	}
	if run.Answered != steps {
		t.Errorf("answered %d of %d expected sequential questions; CLI exit=%d", run.Answered, steps, run.Exit)
	}
	if run.Exit != exit {
		t.Errorf("PTY CLI exit=%d, want %d", run.Exit, exit)
	}
	assertHumanNoRedraw(t, run.Text)
	return !run.TimedOut && run.Answered == steps
}

func assertHumanNoRedraw(t *testing.T, text string) {
	t.Helper()
	plain := humanPlain(text)
	if strings.ContainsAny(plain, "\x1b\r\b") || strings.ContainsAny(plain, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏") {
		t.Error("human output uses terminal redraw, clear-screen, cursor controls or a spinner")
	}
}

func assertHumanNoQuestions(t *testing.T, text string) {
	t.Helper()
	for _, pattern := range []string{humanVersionQuestion, humanClassInput, humanNetworkInput, humanHTTPQuestion, humanHTTPSQuestion, humanResolverQuestion, humanConfirmQuestion} {
		if regexp.MustCompile(pattern).MatchString(humanPlain(text)) {
			t.Error("noninteractive path emitted an input question")
		}
	}
}

func assertHumanReadOnly(t *testing.T, run humanPTYRun) {
	t.Helper()
	(cliRun{calls: run.calls}).assertReadOnly(t)
}

func assertHumanCancelled(t *testing.T, run humanPTYRun) {
	t.Helper()
	if !regexp.MustCompile(`(?i)cancel(?:led|ed)?|declined|no changes|no mutations`).MatchString(run.Text) {
		t.Error("declining confirmation did not truthfully describe cancellation/no changes")
	}
	assertHumanReadOnly(t, run)
	if run.Answered > 0 {
		assertHumanLogoOnce(t, run.Text)
	}
}

func assertHumanLogoOnce(t *testing.T, text string) {
	t.Helper()
	// Stable extracts from the supplied 77x15 asset, not an assertion about
	// every row, terminal padding, status layout, or optional SGR colors.
	const paasRow = "░▒▓███████▓▒░  ░▒▓██████▓▒░  ░▒▓██████▓▒░  ░▒▓███████▓▒░"
	const engineRow = "░▒▓████████▓▒░░▒▓███████▓▒░  ░▒▓██████▓▒░ ░▒▓█▓▒░░▒▓███████▓▒░ ░▒▓████████▓▒░"
	plain := humanPlain(text)
	if strings.Count(plain, paasRow) != 1 || strings.Count(plain, engineRow) != 1 {
		t.Error("TTY startup must show the fixed stacked BlurVision PaaS Engine logo exactly once")
	}
	if !strings.HasPrefix(strings.TrimSpace(plain), paasRow) || strings.Index(plain, paasRow) > strings.Index(plain, engineRow) {
		t.Error("fixed logo is not the startup banner in PaaS / Engine order")
	}
}

func assertHumanSummary(t *testing.T, text string, values ...string) {
	t.Helper()
	plain := strings.ToLower(humanPlain(text))
	for _, value := range append([]string{syntheticContext}, values...) {
		if !strings.Contains(plain, strings.ToLower(value)) {
			t.Errorf("pre-confirmation summary omits %q", value)
		}
	}
	if !regexp.MustCompile(`(?i)changes|will (?:install|update|remove)|intended|scope`).MatchString(plain) {
		t.Error("pre-confirmation summary omits intended changes/scope")
	}
	if !regexp.MustCompile(`(?:y/N|(?i:\[n\]|default[^ \n]*[: =]+no|\[no\]|\(no\)))`).MatchString(humanPlain(text)) {
		t.Error("confirmation does not indicate the safe NO default")
	}
}
