package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	operatorruntime "github.com/mirzawho/paas-engine/modules/operator/internal/operator"
	"go.yaml.in/yaml/v3"
)

const paasctlReleaseAPI = "https://api.github.com/repos/mirzawho/paas-engine/releases"

type paasctlBuildCache struct {
	sync.Once
	assets map[string][]byte
	err    string
}

var paasctlBuilt, paasctlHistoricalBuilt paasctlBuildCache

var paasctlScriptSnapshot struct {
	sync.Once
	body []byte
}

// This is the full source revision recorded in published operator-v0.1.0.
const paasctlHistoricalSource = "3b0a3013614e54683fb6ad890e0a985a450c60b3c40d3ea21e4aa8905ea28165"

func paasctlBuilderPackage(t *testing.T) string {
	t.Helper()
	return paasctlBuildPackage(t, false)
}

func paasctlBuildPackage(t *testing.T, historical bool) string {
	t.Helper()
	cache := &paasctlBuilt
	if historical {
		cache = &paasctlHistoricalBuilt
	}
	cache.Do(func() {
		// This helper does not invoke package's recursive test target: that would
		// recurse into this suite. It is not evidence for those separate gates.
		root, err := filepath.Abs("../..")
		if err != nil {
			cache.err = "cannot resolve module"
			return
		}
		toolbin := os.Getenv("PAASCTL_CONTRACT_TOOLBIN")
		if toolbin == "" {
			toolbin = filepath.Join(root, "bin")
		}
		for _, name := range []string{"controller-gen-v0.23.0", "kustomize-v5.8.3"} {
			if info, err := os.Stat(filepath.Join(toolbin, name)); err != nil || !info.Mode().IsRegular() {
				cache.err = "offline prerequisite missing: pinned " + name
				return
			}
		}
		copyRoot := filepath.Join(t.TempDir(), "module")
		copySource := paasctlCopyModule
		if historical {
			copySource = paasctlCopyHistoricalModule
		}
		if err := copySource(root, copyRoot); err != nil {
			cache.err = "cannot isolate builder source"
			return
		}
		out := filepath.Join(copyRoot, "bin")
		if os.MkdirAll(out, 0700) != nil {
			cache.err = "cannot create builder output"
			return
		}
		archive, id := testDockerArchive(t)
		archivePath := filepath.Join(copyRoot, "saved-image.tar")
		writeTestFile(t, archivePath, archive)
		docker := filepath.Join(out, "docker-transport")
		executable, err := os.Executable()
		if err != nil {
			cache.err = "cannot locate test transport executable"
			return
		}
		wrapper := "#!/bin/sh\nexec \"$PAASCTL_CONTRACT_EXECUTABLE\" -test.run='^TestPaasctlContractTransport$' -- docker \"$@\"\n"
		if os.WriteFile(docker, []byte(wrapper), 0700) != nil {
			cache.err = "cannot create Docker double"
			return
		}
		gate := filepath.Join(out, "already-validated-gates")
		if os.WriteFile(gate, []byte("#!/bin/sh\n# Test-only: no recursive build/test/cluster execution.\nexit 0\n"), 0700) != nil {
			cache.err = "cannot create nested gate double"
			return
		}
		cmd := exec.Command("make", "--no-print-directory", "package", "LOCALBIN="+out,
			"CONTROLLER_GEN="+filepath.Join(toolbin, "controller-gen-v0.23.0"),
			"KUSTOMIZE="+filepath.Join(toolbin, "kustomize-v5.8.3"), "MAKE="+gate, "DOCKER="+docker)
		cmd.Dir = copyRoot
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "IMAGE="+testImage,
			"SOURCE_REVISION="+testSource, "PLATFORM=linux/arm64", "INGRESS_CLASS=traefik", "NETWORK_MODE=http",
			"TRAEFIK_HTTP_ENTRYPOINT=web", "TRAEFIK_HTTPS_ENTRYPOINT=websecure", "TRAEFIK_CERTIFICATE_RESOLVER=letsencrypt",
			"PAASCTL_CONTRACT_HELPER=1", "PAASCTL_CONTRACT_EXECUTABLE="+executable,
			"PAASCTL_CONTRACT_ARCHIVE="+archivePath, "PAASCTL_CONTRACT_IMAGE_ID="+id)
		// TARGET_NAMESPACES must be absent, not an empty inherited override.
		var env []string
		for _, value := range cmd.Env {
			if !strings.HasPrefix(value, "TARGET_NAMESPACES=") {
				env = append(env, value)
			}
		}
		cmd.Env = env
		if historical {
			cmd.Env = append(cmd.Env, "TARGET_NAMESPACES="+testScope)
		}
		output, err := cmd.CombinedOutput()
		if err != nil {
			// The isolated source path must not enter transferable diagnostics.
			cache.err = "actual Makefile package recipe failed: " + strings.ReplaceAll(string(output), copyRoot, "<ISOLATED_MODULE>")
			return
		}
		cache.assets = map[string][]byte{}
		for _, name := range testAssets {
			body, err := os.ReadFile(filepath.Join(out, "package", name))
			if err != nil {
				cache.err = "real builder omitted " + name
				return
			}
			cache.assets[name] = body
		}
	})
	if cache.err != "" {
		t.Fatal(cache.err)
	}
	dir := t.TempDir()
	for name, body := range cache.assets {
		writeTestFile(t, filepath.Join(dir, name), body)
	}
	if err := Prepare(dir, testVersion, testSource); err != nil {
		t.Fatalf("Prepare rejected actual builder output before CLI execution: %v", err)
	}
	if err := Verify(dir, testVersion, testSource); err != nil {
		t.Fatalf("actual builder setup failed Verify: %v", err)
	}
	return dir
}

func paasctlCopyHistoricalModule(source, destination string) error {
	cmd := exec.Command("git", "archive", "--format=tar", paasctlHistoricalSource+":modules/operator")
	cmd.Dir = filepath.Clean(filepath.Join(source, "../.."))
	body, err := cmd.Output()
	if err != nil {
		return errors.New("historical builder source unavailable locally; no fetch attempted")
	}
	reader := tar.NewReader(bytes.NewReader(body))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(header.Name)
		if name == ".." || strings.HasPrefix(name, "../") || filepath.IsAbs(name) {
			return errors.New("invalid historical source path")
		}
		path := filepath.Join(destination, name)
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(path, 0700); err != nil {
				return err
			}
			continue
		}
		if header.Typeflag != tar.TypeReg {
			return errors.New("nonregular historical source")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		contents, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, contents, 0600); err != nil {
			return err
		}
	}
}

func paasctlCopyModule(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "bin" || entry.Name() == ".git" {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(destination, rel), 0700)
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("builder copy requires regular source files")
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(destination, rel), body, 0600)
	})
}

func paasctlObjects(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	objects, err := paasctlDecodeObjects(body)
	if err != nil {
		t.Fatal("transport received invalid Kubernetes YAML/JSON")
	}
	return objects
}

func paasctlDecodeObjects(body []byte) ([]map[string]any, error) {
	var result []map[string]any
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	for {
		var object map[string]any
		err := decoder.Decode(&object)
		if errors.Is(err, io.EOF) {
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		if len(object) == 0 {
			continue
		}
		if object["kind"] == "List" {
			for _, item := range object["items"].([]any) {
				result = append(result, mapping(item))
			}
		} else {
			result = append(result, object)
		}
	}
}

type paasctlCall struct {
	Client   string           `json:"client"`
	Args     []string         `json:"args"`
	Mutation bool             `json:"mutation"`
	Objects  []map[string]any `json:"objects,omitempty"`
	Body     string           `json:"body,omitempty"`
}
type paasctlResult struct {
	Status      string         `json:"status"`
	Message     string         `json:"message"`
	FailedStage string         `json:"failedStage"`
	Data        map[string]any `json:"data"`
}
type paasctlExecution struct {
	exit               int
	stdout             string
	result             paasctlResult
	calls              []paasctlCall
	answered, timedOut bool
	state              []map[string]any
	steps              int
	chunks             []string
}

type paasctlQuestion struct {
	Expect string `json:"expect"`
	Send   string `json:"send"`
}

func paasctlRun(t *testing.T, assets, mode string, terminal bool, args ...string) paasctlExecution {
	t.Helper()
	return paasctlRunWithState(t, assets, mode, terminal, nil, args...)
}

func paasctlRunWithState(t *testing.T, assets, mode string, terminal bool, initial []map[string]any, args ...string) paasctlExecution {
	t.Helper()
	return paasctlRunConversation(t, assets, mode, terminal, initial, nil, args...)
}

func paasctlRunConversation(t *testing.T, assets, mode string, terminal bool, initial []map[string]any, questions []paasctlQuestion, args ...string) paasctlExecution {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if os.Mkdir(bin, 0700) != nil {
		t.Fatal("cannot isolate client PATH")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("cannot locate test executable")
	}
	for _, client := range []string{"kubectl", "curl", "docker", "podman", "wget", "helm", "git", "python", "python3", "go"} {
		body := "#!/bin/sh\nexec \"$PAASCTL_CONTRACT_EXECUTABLE\" -test.run='^TestPaasctlContractTransport$' -- " + client + " \"$@\"\n"
		if os.WriteFile(filepath.Join(bin, client), []byte(body), 0700) != nil {
			t.Fatal("cannot write transport wrapper")
		}
	}
	for _, utility := range []string{"bash", "sh", "jq", "cat", "mktemp", "rm", "rmdir", "mkdir", "sha256sum", "shasum", "openssl", "date", "base64", "tr", "sed", "awk", "grep", "cut", "head", "tail", "wc", "sort", "cmp", "cp", "mv", "chmod", "sleep", "dirname", "basename", "env", "readlink", "find", "xargs", "uname", "tee", "touch", "tar", "od", "uniq"} {
		path, err := exec.LookPath(utility)
		if err == nil {
			if os.Symlink(path, filepath.Join(bin, utility)) != nil {
				t.Fatal("cannot expose shell utility")
			}
		}
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Fatal("offline prerequisite: jq missing")
	}
	script, err := filepath.Abs("../../../../paasctl.sh")
	if err != nil {
		t.Fatal("cannot resolve CLI entrypoint")
	}
	// One immutable public entrypoint snapshot per test process prevents concurrent
	// production edits from changing the implementation midway through a suite.
	paasctlScriptSnapshot.Do(func() { paasctlScriptSnapshot.body = readTestFile(t, script) })
	t.Logf("CLI snapshot SHA256=%s", testDigest(paasctlScriptSnapshot.body))
	script = filepath.Join(dir, "paasctl.sh")
	writeTestFile(t, script, paasctlScriptSnapshot.body)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("offline prerequisite: bash missing")
	}
	log := filepath.Join(dir, "calls.jsonl")
	state := filepath.Join(dir, "state.json")
	if initial == nil {
		initial = []map[string]any{}
	}
	writeTestFile(t, state, testJSON(t, map[string]any{"objects": initial}))
	kubeconfig := filepath.Join(dir, "kubeconfig")
	writeTestFile(t, kubeconfig, []byte("apiVersion: v1\nkind: Config\ncontexts: []\n"))
	env := []string{"PATH=" + bin, "HOME=" + dir, "TMPDIR=" + dir, "LC_ALL=C", "TERM=dumb", "KUBECONFIG=" + kubeconfig,
		"PAASCTL_CONTRACT_HELPER=1", "PAASCTL_CONTRACT_EXECUTABLE=" + executable, "PAASCTL_CONTRACT_LOG=" + log,
		"PAASCTL_CONTRACT_ASSETS=" + assets, "PAASCTL_CONTRACT_MODE=" + mode, "PAASCTL_CONTRACT_STATE=" + state}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bash, append([]string{script}, args...)...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader("")
	if terminal {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Fatal("PTY prerequisite: Python 3 missing")
		}
		spec := testJSON(t, map[string]any{"command": append([]string{bash, script}, args...), "steps": questions})
		cmd = exec.CommandContext(ctx, python, "-c", paasctlPTY)
		cmd.Env, cmd.Stdin = env, bytes.NewReader(spec)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &stdout, &stderr, time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("CLI exceeded bounded transport test deadline")
	}
	run := paasctlExecution{stdout: stdout.String()}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal("could not start CLI transport test")
		}
		run.exit = exit.ExitCode()
	}
	if terminal {
		var response struct {
			Text               string
			Exit               int
			Answered, TimedOut bool
			Steps              int
			Chunks             []string
		}
		if json.Unmarshal(stdout.Bytes(), &response) != nil {
			t.Fatalf("PTY driver did not return a transcript: %s", strings.ReplaceAll(stderr.String(), dir, "<TEST_DIR>"))
		}
		run.stdout, run.exit, run.answered, run.timedOut = response.Text, response.Exit, response.Answered, response.TimedOut
		run.steps, run.chunks = response.Steps, response.Chunks
	} else if strings.Contains(strings.Join(args, " "), "json") {
		decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
		if decoder.Decode(&run.result) != nil {
			t.Fatal("CLI stdout is not one JSON result")
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			t.Fatal("CLI returned trailing non-JSON content")
		}
	}
	if file, err := os.Open(log); err == nil {
		defer file.Close()
		decoder := json.NewDecoder(file)
		for {
			var call paasctlCall
			err := decoder.Decode(&call)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal("malformed transport log")
			}
			run.calls = append(run.calls, call)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal("cannot read transport log")
	}
	var final struct {
		Objects []map[string]any `json:"objects"`
	}
	if json.Unmarshal(readTestFile(t, state), &final) != nil {
		t.Fatal("invalid final API state")
	}
	run.state = final.Objects
	return run
}

// A real PTY tests human mode; choose number 2 only after a numbered version
// menu. Legacy free-text prompting is terminated rather than timed out.
const paasctlPTY = `
import errno,json,os,pty,re,select,signal,sys,termios,time
spec=json.load(sys.stdin)
pid,fd=pty.fork()
if pid == 0:
    attrs=termios.tcgetattr(0)
    attrs[3] &= ~termios.ECHO
    termios.tcsetattr(0,termios.TCSANOW,attrs)
    os.execve(spec['command'][0],spec['command'],os.environ)
raw=b''; answered=False; stopped=False; timedout=False; status=None
steps=spec.get('steps'); index=0; offset=0; chunks=[]
deadline=time.monotonic()+30
while True:
    if time.monotonic()>deadline:
        timedout=True
        break
    ready,_,_=select.select([fd],[],[],0.03)
    if ready:
        try:
            data=os.read(fd,65536)
            if not data: break
            raw+=data
        except OSError as e:
            if e.errno==errno.EIO: break
            raise
    text=raw.decode('utf-8','replace')
    if steps is not None and index<len(steps) and re.search(steps[index]['expect'],text[offset:]):
        chunks.append(text[offset:]); offset=len(text)
        os.write(fd,steps[index]['send'].encode('utf-8')); index+=1
    elif steps is not None and not stopped and re.search(r'(?im)^[^\n{}]*(?:choice|proceed|entrypoint|resolver|version)[^\n{}]*[:?>]\s*$',text[offset:]):
        os.write(fd,b'\x04'); stopped=True
    elif steps is None and not answered and re.search(r'(?m)^\s*2[.)\]: -]+operator-v',text) and re.search(r'(?i)(choice|choose|select|version)[^\n]*[:?>]\s*$',text):
        os.write(fd,b'2\n'); answered=True
    elif steps is None and not answered and not stopped and re.search(r'(?i)target version[^\n]*required\):\s*$',text):
        os.write(fd,b'\x04'); stopped=True
    p,s=os.waitpid(pid,os.WNOHANG)
    if p: status=s; break
if status is None:
    p,s=os.waitpid(pid,os.WNOHANG)
    if p: status=s
if status is None:
    try: os.kill(pid,signal.SIGKILL)
    except ProcessLookupError: pass
    _,status=os.waitpid(pid,0)
os.close(fd)
code=os.WEXITSTATUS(status) if os.WIFEXITED(status) else 128+os.WTERMSIG(status)
json.dump({'Text':raw.decode('utf-8','replace').replace('\r\n','\n'),'Exit':code,'Answered':answered,'TimedOut':timedout,'Steps':index,'Chunks':chunks},sys.stdout)
`

func paasctlWords(args []string) []string {
	var words []string
	flags := map[string]bool{"--context": true, "--request-timeout": true, "--namespace": true, "-n": true, "--output": true, "-o": true, "--selector": true, "-l": true, "--field-selector": true, "--timeout": true, "-f": true, "--filename": true, "--validate": true}
	for i := 0; i < len(args); i++ {
		if flags[args[i]] {
			i++
		} else if !strings.HasPrefix(args[i], "-") {
			words = append(words, args[i])
		}
	}
	return words
}

func paasctlFlag(args []string, name string) string {
	for i, arg := range args {
		if strings.HasPrefix(arg, name+"=") {
			return strings.TrimPrefix(arg, name+"=")
		}
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Invoked only by test-owned wrappers. All unrecognized external operations
// are recorded and rejected; no real transport client is reachable on PATH.
func TestPaasctlContractTransport(t *testing.T) {
	if os.Getenv("PAASCTL_CONTRACT_HELPER") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			os.Exit(paasctlTransport(os.Args[i+1], os.Args[i+2:]))
		}
	}
	os.Exit(98)
}

func TestPaasctlContractTransportServesRealAssets(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	t.Setenv("PAASCTL_CONTRACT_ASSETS", dir)
	t.Setenv("PAASCTL_CONTRACT_LOG", filepath.Join(t.TempDir(), "calls.jsonl"))
	t.Setenv("PAASCTL_CONTRACT_STATE", filepath.Join(t.TempDir(), "state.json"))
	writeTestFile(t, os.Getenv("PAASCTL_CONTRACT_STATE"), []byte(`{"objects":[]}`))
	for _, name := range append(append([]string{}, testAssets...), "SHA256SUMS") {
		destination := filepath.Join(t.TempDir(), name)
		url := "https://github.com/mirzawho/paas-engine/releases/download/" + testVersion + "/" + name
		if code := paasctlTransport("curl", []string{"--output", destination, url}); code != 0 {
			t.Fatalf("transport failed real asset %s: %d", name, code)
		}
		if !bytes.Equal(readTestFile(t, destination), readTestFile(t, filepath.Join(dir, name))) {
			t.Fatal("transport changed builder output")
		}
	}
	response, err := os.CreateTemp(t.TempDir(), "transport-response")
	if err != nil {
		t.Fatal("cannot capture transport response")
	}
	stdout := os.Stdout
	os.Stdout = response
	code := paasctlTransport("kubectl", []string{"apply", "-f", filepath.Join(dir, "install.yaml"), "-l", stageLabel + "=bootstrap", "-o", "json"})
	os.Stdout = stdout
	if response.Close() != nil {
		t.Fatal("cannot finish transport response")
	}
	if code != 0 {
		t.Fatalf("staged transport failed: %d", code)
	}
	var state struct {
		Objects []map[string]any `json:"objects"`
	}
	if json.Unmarshal(readTestFile(t, os.Getenv("PAASCTL_CONTRACT_STATE")), &state) != nil || len(state.Objects) != 6 {
		t.Fatal("transport did not select the six real bootstrap resources")
	}
	for _, object := range state.Objects {
		if nested(object, "metadata", "labels", stageLabel) != "bootstrap" {
			t.Fatal("transport applied runtime early")
		}
		if object["kind"] == "Job" && object["status"] != nil {
			t.Fatal("transport fabricated Job completion at apply time")
		}
	}
	wait := paasctlCall{Client: "kubectl", Args: []string{"wait", "jobs.batch/operator-bootstrap", "--for=condition=Complete"}}
	if code := paasctlKubectl(wait, paasctlWords(wait.Args)); code != 0 {
		t.Fatalf("valid real bootstrap wait failed: %d", code)
	}
	if json.Unmarshal(readTestFile(t, os.Getenv("PAASCTL_CONTRACT_STATE")), &state) != nil {
		t.Fatal("cannot inspect waited state")
	}
	job := paasctlFind(state.Objects, "batch/v1|Job|paas-system|operator-bootstrap")
	if job == nil || job["status"] == nil {
		t.Fatal("wait did not transition a valid applied Job")
	}
	options := map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]any{"uid": "wrong-uid", "resourceVersion": nested(job, "metadata", "resourceVersion")}}
	deletion := paasctlCall{Client: "kubectl", Args: []string{"delete", "--raw", "/apis/batch/v1/namespaces/paas-system/jobs/operator-bootstrap"}, Mutation: true, Objects: []map[string]any{options}}
	if code := paasctlKubectl(deletion, []string{"delete"}); code == 0 {
		t.Fatal("API double accepted mismatched UID deletion")
	}
	if json.Unmarshal(readTestFile(t, os.Getenv("PAASCTL_CONTRACT_STATE")), &state) != nil || paasctlFind(state.Objects, paasctlObjectID(job)) == nil {
		t.Fatal("rejected UID deletion lost Job")
	}
}

func paasctlTransport(client string, args []string) int {
	if client == "docker" && os.Getenv("PAASCTL_CONTRACT_ARCHIVE") != "" {
		switch {
		case len(args) >= 2 && args[0] == "buildx" && args[1] == "build":
			fmt.Println(os.Getenv("PAASCTL_CONTRACT_IMAGE_ID"))
			return 0
		case len(args) >= 2 && args[0] == "buildx" && args[1] == "version":
			fmt.Println("github.com/docker/buildx v0.30.0 test-double")
			return 0
		case len(args) >= 2 && args[0] == "image" && args[1] == "inspect":
			if paasctlFlag(args, "--format") == "{{.Os}}/{{.Architecture}}" {
				fmt.Println("linux/arm64")
			} else {
				fmt.Println(os.Getenv("PAASCTL_CONTRACT_IMAGE_ID"))
			}
			return 0
		case len(args) >= 2 && args[0] == "image" && args[1] == "save":
			body, err := os.ReadFile(os.Getenv("PAASCTL_CONTRACT_ARCHIVE"))
			if err != nil || os.WriteFile(paasctlFlag(args, "--output"), body, 0600) != nil {
				return 98
			}
			return 0
		}
		return 97
	}
	call := paasctlCall{Client: client, Args: args}
	words := paasctlWords(args)
	if client == "kubectl" && len(words) > 0 {
		verb := words[0]
		call.Mutation = verb == "apply" || verb == "create" || verb == "replace" || verb == "patch" || verb == "delete" || verb == "scale" || verb == "annotate" || verb == "label"
		if paasctlFlag(args, "--dry-run") != "" {
			call.Mutation = false
		}
		if file := paasctlFlag(args, "-f"); file != "" {
			var body []byte
			var err error
			if file == "-" {
				body, err = io.ReadAll(os.Stdin)
			} else {
				body, err = os.ReadFile(file)
			}
			if err != nil {
				return 98
			}
			call.Body = string(body)
			call.Objects, err = paasctlDecodeObjects(body)
			if err != nil {
				return 98
			}
			selector := paasctlFlag(args, "--selector")
			if selector == "" {
				selector = paasctlFlag(args, "-l")
			}
			if selector != "" {
				key, value, ok := strings.Cut(selector, "=")
				if !ok {
					return 97
				}
				var selected []map[string]any
				for _, object := range call.Objects {
					if nested(object, "metadata", "labels", key) == value {
						selected = append(selected, object)
					}
				}
				call.Objects = selected
			}
		}
	}
	log, err := os.OpenFile(os.Getenv("PAASCTL_CONTRACT_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return 98
	}
	err = json.NewEncoder(log).Encode(call)
	log.Close()
	if err != nil {
		return 98
	}
	if client == "curl" {
		return paasctlCurl(args)
	}
	if client != "kubectl" || len(words) == 0 {
		return 97
	}
	return paasctlKubectl(call, words)
}

func paasctlCurl(args []string) int {
	url := ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "https://") {
			url = arg
		}
	}
	mode := os.Getenv("PAASCTL_CONTRACT_MODE")
	var body []byte
	if url == paasctlReleaseAPI {
		if mode == "release-api-failure" {
			return 22
		}
		body = []byte(`[{"tag_name":"operator-v1.10.0"},{"tag_name":"not-an-operator"},{"tag_name":"operator-v1.2.3"},{"tag_name":"operator-v1.9.0-rc.1"},{"tag_name":"operator-v1.9.0"},{"tag_name":"operator-v01.1.0"}]`)
		if mode == "empty-releases" {
			body = []byte(`[{"tag_name":"unrelated-v1.0.0"}]`)
		}
	} else {
		prefix := "https://github.com/mirzawho/paas-engine/releases/download/"
		if !strings.HasPrefix(url, prefix) || mode == "download-failure" {
			return 22
		}
		parts := strings.Split(strings.TrimPrefix(url, prefix), "/")
		if len(parts) != 2 || !versionPattern.MatchString(parts[0]) {
			return 22
		}
		allowed := map[string]bool{"install.yaml": true, "operator-image.tar": true, "metadata.txt": true, "SHA256SUMS": true}
		if !allowed[parts[1]] {
			return 22
		}
		var err error
		body, err = os.ReadFile(filepath.Join(os.Getenv("PAASCTL_CONTRACT_ASSETS"), parts[1]))
		if err != nil {
			return 22
		}
	}
	output := paasctlFlag(args, "--output")
	if output == "" {
		output = paasctlFlag(args, "-o")
	}
	if output != "" {
		if os.WriteFile(output, body, 0600) != nil {
			return 98
		}
	} else {
		os.Stdout.Write(body)
	}
	if paasctlFlag(args, "--write-out") != "" || paasctlFlag(args, "-w") != "" {
		fmt.Print("200")
	}
	return 0
}

func paasctlKubectl(call paasctlCall, words []string) int {
	verb := words[0]
	if verb == "config" && len(words) > 1 && words[1] == "current-context" {
		fmt.Println("synthetic-release")
		return 0
	}
	if verb == "version" {
		fmt.Println(`{"serverVersion":{"gitVersion":"v1.37.0"}}`)
		return 0
	}
	if verb == "auth" {
		fmt.Println("yes")
		return 0
	}
	if !call.Mutation && len(call.Objects) > 0 {
		if paasctlFlag(call.Args, "--dry-run") == "server" {
			if os.Getenv("PAASCTL_CONTRACT_MODE") == "admission-unavailable" {
				return 1
			}
			if len(call.Objects) != 1 || call.Objects[0]["kind"] != "Application" {
				return 97
			}
			body, err := os.ReadFile(os.Getenv("PAASCTL_CONTRACT_STATE"))
			if err != nil {
				return 98
			}
			var state struct {
				Objects []map[string]any `json:"objects"`
			}
			if json.Unmarshal(body, &state) != nil {
				return 98
			}
			runtimeReady, hook := false, false
			for _, object := range state.Objects {
				if object["kind"] == "Deployment" && object["status"] != nil {
					runtimeReady = true
				}
				if object["kind"] == "ValidatingWebhookConfiguration" && object["webhooks"] != nil {
					hook = true
				}
			}
			if !runtimeReady || !hook {
				return 1
			}
		}
		if len(call.Objects) == 1 {
			json.NewEncoder(os.Stdout).Encode(call.Objects[0])
		} else {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"apiVersion": "v1", "kind": "List", "items": call.Objects})
		}
		return 0
	}
	statePath := os.Getenv("PAASCTL_CONTRACT_STATE")
	body, err := os.ReadFile(statePath)
	if err != nil {
		return 98
	}
	var state struct {
		Objects []map[string]any `json:"objects"`
	}
	if json.Unmarshal(body, &state) != nil {
		return 98
	}
	if call.Mutation && verb == "scale" {
		if len(words) < 2 {
			return 97
		}
		resource, name, ok := strings.Cut(words[1], "/")
		if !ok {
			return 97
		}
		if paasctlFlag(call.Args, "--replicas") != "0" || paasctlFlag(call.Args, "--resource-version") == "" || paasctlFlag(call.Args, "--current-replicas") == "" {
			return 97
		}
		for _, object := range state.Objects {
			if !paasctlResourceMatches(resource, object) || nested(object, "metadata", "name") != name {
				continue
			}
			if paasctlFlag(call.Args, "--resource-version") != nested(object, "metadata", "resourceVersion") {
				fmt.Fprintln(os.Stderr, "Conflict")
				return 1
			}
			spec := mapping(object["spec"])
			current := spec["replicas"]
			if current == nil {
				current = 1
			}
			if fmt.Sprint(current) != paasctlFlag(call.Args, "--current-replicas") {
				fmt.Fprintln(os.Stderr, "Conflict")
				return 1
			}
			spec["replicas"] = 0
			object["status"] = map[string]any{"observedGeneration": 1, "replicas": 0, "updatedReplicas": 0, "readyReplicas": 0, "availableReplicas": 0}
			mapping(object["metadata"])["resourceVersion"] = "200"
			encoded, _ := json.Marshal(state)
			if os.WriteFile(statePath, encoded, 0600) != nil {
				return 98
			}
			return 0
		}
		return 1
	}
	if call.Mutation {
		if verb != "apply" && verb != "create" && verb != "replace" && verb != "delete" {
			return 97
		}
		mode := os.Getenv("PAASCTL_CONTRACT_MODE")
		if verb == "delete" {
			raw := paasctlFlag(call.Args, "--raw")
			if raw == "" || len(call.Objects) != 1 || call.Objects[0]["kind"] != "DeleteOptions" {
				return 97
			}
			parts := strings.Split(strings.Trim(raw, "/"), "/")
			if len(parts) < 2 {
				return 97
			}
			resource, name := parts[len(parts)-2], parts[len(parts)-1]
			wantedUID := nested(call.Objects[0], "preconditions", "uid")
			wantedRV := nested(call.Objects[0], "preconditions", "resourceVersion")
			if wantedUID == nil || wantedRV == nil {
				return 97
			}
			found := -1
			for i, object := range state.Objects {
				if paasctlResourceMatches(resource, object) && nested(object, "metadata", "name") == name {
					found = i
					break
				}
			}
			if found < 0 {
				fmt.Fprintln(os.Stderr, "NotFound")
				return 1
			}
			object := state.Objects[found]
			if mode == "delete-uid-race" {
				mapping(object["metadata"])["uid"] = "synthetic-replacement-uid"
				encoded, _ := json.Marshal(state)
				_ = os.WriteFile(statePath, encoded, 0600)
			}
			if nested(object, "metadata", "uid") != wantedUID || nested(object, "metadata", "resourceVersion") != wantedRV {
				fmt.Fprintln(os.Stderr, "Conflict")
				return 1
			}
			state.Objects = append(state.Objects[:found], state.Objects[found+1:]...)
			encoded, _ := json.Marshal(state)
			if os.WriteFile(statePath, encoded, 0600) != nil {
				return 98
			}
			fmt.Println(`{"apiVersion":"v1","kind":"Status","status":"Success"}`)
			return 0
		}
		for _, object := range call.Objects {
			if mode == "runtime-apply-failure" && nested(object, "metadata", "labels", stageLabel) == "runtime" {
				fmt.Fprintln(os.Stderr, "synthetic apply failure")
				return 1
			}
			meta := mapping(object["metadata"])
			if meta == nil || stringValue(meta["name"]) == "" || stringValue(object["apiVersion"]) == "" || stringValue(object["kind"]) == "" {
				return 97
			}
			found := -1
			for i, current := range state.Objects {
				if paasctlObjectID(current) == paasctlObjectID(object) {
					found = i
					break
				}
			}
			if found >= 0 {
				current := state.Objects[found]
				if verb == "create" {
					fmt.Fprintln(os.Stderr, "AlreadyExists")
					return 1
				}
				if uid := meta["uid"]; uid != nil && uid != nested(current, "metadata", "uid") {
					fmt.Fprintln(os.Stderr, "Conflict")
					return 1
				}
				if rv := meta["resourceVersion"]; rv != nil && rv != nested(current, "metadata", "resourceVersion") {
					fmt.Fprintln(os.Stderr, "Conflict")
					return 1
				}
				meta["uid"] = nested(current, "metadata", "uid")
				meta["resourceVersion"] = fmt.Sprint(101 + len(state.Objects))
				if status := current["status"]; status != nil {
					object["status"] = status
				}
			} else {
				if verb == "replace" {
					fmt.Fprintln(os.Stderr, "NotFound")
					return 1
				}
				meta["uid"] = "synthetic-" + stringValue(object["kind"]) + "-" + stringValue(meta["name"])
				meta["resourceVersion"] = "100"
			}
			meta["generation"] = 1
			if object["kind"] == "Deployment" {
				delete(object, "status")
			}
			if found >= 0 {
				state.Objects[found] = object
			} else {
				state.Objects = append(state.Objects, object)
			}
		}
		encoded, _ := json.Marshal(state)
		if os.WriteFile(statePath, encoded, 0600) != nil {
			return 98
		}
		if len(call.Objects) == 1 {
			json.NewEncoder(os.Stdout).Encode(call.Objects[0])
		} else {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"apiVersion": "v1", "kind": "List", "items": call.Objects})
		}
		return 0
	}
	if verb == "wait" || verb == "rollout" {
		resource, name := "", ""
		for _, word := range words[1:] {
			if r, n, ok := strings.Cut(word, "/"); ok {
				resource, name = r, n
				break
			}
		}
		if name == "" {
			return 97
		}
		for _, object := range state.Objects {
			if !paasctlResourceMatches(resource, object) || nested(object, "metadata", "name") != name {
				continue
			}
			kind := object["kind"]
			if kind == "Job" || kind == "Deployment" {
				containers, _ := nested(object, "spec", "template", "spec", "containers").([]any)
				if len(containers) != 1 {
					return 97
				}
				container := mapping(containers[0])
				var args []string
				for _, arg := range container["args"].([]any) {
					value, ok := arg.(string)
					if !ok {
						return 97
					}
					args = append(args, value)
				}
				config, err := operatorruntime.ParseConfig(args)
				if err != nil || config.BootstrapOnly != (kind == "Job") {
					return 1
				}
				if kind == "Job" {
					object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Complete", "status": "True"}}}
					// Model only the observable metadata of admission resources
					// created by successful bootstrap, never real Secret contents.
					id, release := "", ""
					if env, ok := container["env"].([]any); ok {
						for _, raw := range env {
							entry := mapping(raw)
							switch entry["name"] {
							case "PAAS_INSTALLATION_ID":
								id = stringValue(entry["value"])
							case "PAAS_RELEASE_VERSION":
								release = stringValue(entry["value"])
							}
						}
					}
					for _, entry := range []struct{ api, kind, namespace, name string }{{"v1", "Secret", "paas-system", "operator-webhook-tls"}, {"admissionregistration.k8s.io/v1", "ValidatingWebhookConfiguration", "", "operator-validating-webhook"}} {
						meta := map[string]any{"name": entry.name, "uid": "synthetic-" + entry.kind + "-" + entry.name, "resourceVersion": "100", "labels": map[string]any{"app.kubernetes.io/managed-by": "paas-engine"}}
						if entry.namespace != "" {
							meta["namespace"] = entry.namespace
						}
						if id != "" {
							mapping(meta["labels"])["paas.mhmirzaei.ir/installation-id"] = id
							meta["annotations"] = map[string]any{"paas.mhmirzaei.ir/release-version": release}
						}
						dynamic := map[string]any{"apiVersion": entry.api, "kind": entry.kind, "metadata": meta}
						if entry.kind == "ValidatingWebhookConfiguration" {
							dynamic["webhooks"] = []any{map[string]any{"name": "applications.paas.mhmirzaei.ir", "failurePolicy": "Fail", "sideEffects": "None", "admissionReviewVersions": []any{"v1"}, "clientConfig": map[string]any{"caBundle": "c3ludGhldGljLXRlc3QtY2E=", "service": map[string]any{"namespace": "paas-system", "name": "operator-webhook", "path": "/validate-application", "port": 443}}}}
						}
						found := -1
						for i, current := range state.Objects {
							if paasctlObjectID(current) == paasctlObjectID(dynamic) {
								found = i
								break
							}
						}
						if found < 0 {
							state.Objects = append(state.Objects, dynamic)
						}
					}
				} else {
					complete := false
					for _, job := range state.Objects {
						if job["kind"] == "Job" && job["status"] != nil {
							complete = true
						}
					}
					if !complete {
						return 1
					}
					object["status"] = map[string]any{"observedGeneration": 1, "updatedReplicas": 1, "replicas": 1, "readyReplicas": 1, "availableReplicas": 1, "conditions": []any{map[string]any{"type": "Available", "status": "True"}}}
				}
			} else if kind == "CustomResourceDefinition" {
				object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Established", "status": "True"}}}
			} else {
				return 97
			}
			encoded, _ := json.Marshal(state)
			if os.WriteFile(statePath, encoded, 0600) != nil {
				return 98
			}
			return 0
		}
		return 1
	}
	if verb != "get" || len(words) < 2 {
		return 97
	}
	resource := words[1]
	if strings.HasPrefix(resource, "ingressclass") {
		fmt.Println(`{"items":[{"apiVersion":"networking.k8s.io/v1","kind":"IngressClass","metadata":{"name":"traefik"},"spec":{"controller":"traefik.io/ingress-controller"}}]}`)
		return 0
	}
	if resource == "nodes" {
		fmt.Println(`{"items":[{"metadata":{"name":"synthetic-node","labels":{"kubernetes.io/arch":"arm64","kubernetes.io/os":"linux"}},"status":{"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"}}}]}`)
		return 0
	}
	if strings.Contains(strings.Join(words, " "), "middlewares.traefik.io") {
		fmt.Println(`{"spec":{"group":"traefik.io","scope":"Namespaced","names":{"kind":"Middleware"},"versions":[{"name":"v1alpha1","served":true}]},"status":{"conditions":[{"type":"Established","status":"True"}]}}`)
		return 0
	}
	name := ""
	if _, n, ok := strings.Cut(resource, "/"); ok {
		name = n
	} else if len(words) > 2 {
		name = words[2]
	}
	if name != "" {
		queryNamespace := paasctlFlag(call.Args, "--namespace")
		if queryNamespace == "" {
			queryNamespace = paasctlFlag(call.Args, "-n")
		}
		for _, object := range state.Objects {
			if paasctlResourceMatches(strings.Split(resource, "/")[0], object) && nested(object, "metadata", "name") == name && (queryNamespace == "" || nested(object, "metadata", "namespace") == queryNamespace) {
				output := paasctlFlag(call.Args, "-o")
				if output == "" {
					output = paasctlFlag(call.Args, "--output")
				}
				if output == "jsonpath-as-json={.metadata}" {
					json.NewEncoder(os.Stdout).Encode(object["metadata"])
				} else {
					json.NewEncoder(os.Stdout).Encode(object)
				}
				return 0
			}
		}
		if strings.Contains(strings.Join(call.Args, " "), "--ignore-not-found") {
			return 0
		}
		fmt.Fprintln(os.Stderr, "NotFound")
		return 1
	}
	var selected []map[string]any
	namespace := paasctlFlag(call.Args, "--namespace")
	if namespace == "" {
		namespace = paasctlFlag(call.Args, "-n")
	}
	for _, object := range state.Objects {
		for _, r := range strings.Split(resource, ",") {
			if paasctlResourceMatches(r, object) && (namespace == "" || nested(object, "metadata", "namespace") == namespace) {
				selected = append(selected, object)
				break
			}
		}
	}
	if selected == nil {
		selected = []map[string]any{}
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"apiVersion": "v1", "kind": "List", "items": selected})
	return 0
}

func paasctlObjectID(object map[string]any) string {
	return strings.Join([]string{stringValue(object["apiVersion"]), stringValue(object["kind"]), stringValue(nested(object, "metadata", "namespace")), stringValue(nested(object, "metadata", "name"))}, "|")
}

func paasctlResourceMatches(resource string, object map[string]any) bool {
	resource = strings.ToLower(strings.Split(resource, ".")[0])
	aliases := map[string]string{"deploy": "deployment", "deployments": "deployment", "cm": "configmap", "configmaps": "configmap", "sa": "serviceaccount", "serviceaccounts": "serviceaccount", "svc": "service", "services": "service", "jobs": "job", "roles": "role", "rolebindings": "rolebinding", "clusterroles": "clusterrole", "clusterrolebindings": "clusterrolebinding", "crd": "customresourcedefinition", "customresourcedefinitions": "customresourcedefinition", "secrets": "secret", "validatingwebhookconfigurations": "validatingwebhookconfiguration", "namespaces": "namespace", "applications": "application"}
	if normalized := aliases[resource]; normalized != "" {
		resource = normalized
	}
	return resource == strings.ToLower(stringValue(object["kind"]))
}
