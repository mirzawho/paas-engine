package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	operatorruntime "github.com/mirzawho/paas-engine/modules/operator/internal/operator"
)

// These suites use the Makefile's real render and metadata-emission recipe.
// Only image transport, nested build/test gates and external clients are doubled.
func TestConsumeActualBuilderOutputWithPaasctlOffline(t *testing.T) {
	packageDir := paasctlBuilderPackage(t)
	manifest := paasctlObjects(t, readTestFile(t, filepath.Join(packageDir, "install.yaml")))
	var bootstrapArgs []string
	for _, object := range manifest {
		if object["kind"] == "Job" {
			bootstrapArgs = paasctlArguments(t, object)
		}
	}
	config, err := operatorruntime.ParseConfig(bootstrapArgs)
	if err != nil || !config.BootstrapOnly {
		t.Fatalf("real builder bootstrap arguments are not accepted by runtime: %v", err)
	}
	positional := append([]string{}, bootstrapArgs...)
	for i, arg := range positional {
		if arg == "--bootstrap-only" {
			positional[i] = "bootstrap-only"
		}
	}
	if _, err := operatorruntime.ParseConfig(positional); err == nil {
		t.Fatal("runtime accepted positional bootstrap-only")
	}
	run := paasctlRun(t, packageDir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if run.exit != 0 || run.result.Status != "success" {
		t.Errorf("actual builder package rejected: exit=%d status=%q message=%q", run.exit, run.result.Status, run.result.Message)
	}
	paasctlWantDownloads(t, run.calls, testVersion)
	var applied []map[string]any
	jobIndex, waitIndex, runtimeIndex := -1, -1, -1
	for i, call := range run.calls {
		if call.Client != "kubectl" {
			continue
		}
		words := paasctlWords(call.Args)
		if len(words) > 0 && words[0] == "wait" && strings.Contains(strings.Join(words, " "), "job") {
			waitIndex = i
		}
		if !call.Mutation {
			continue
		}
		for _, object := range call.Objects {
			stage := nested(object, "metadata", "labels", stageLabel)
			if stage == "bootstrap" || stage == "runtime" {
				if len(words) == 0 || words[0] != "apply" {
					t.Error("installation resources must be applied from the actual staged manifest")
				}
				applied = append(applied, object)
			}
			if object["kind"] == "Job" {
				jobIndex = i
				args := paasctlArguments(t, object)
				if !reflect.DeepEqual(args, bootstrapArgs) {
					t.Errorf("CLI changed real bootstrap argument shape: got %v want %v", args, bootstrapArgs)
				}
				parsed, err := operatorruntime.ParseConfig(args)
				if err != nil || !parsed.BootstrapOnly {
					t.Errorf("CLI bootstrap arguments rejected by actual runtime: %v", err)
				}
			}
			if stage == "runtime" && runtimeIndex < 0 {
				runtimeIndex = i
			}
		}
	}
	if jobIndex < 0 || waitIndex <= jobIndex || runtimeIndex <= waitIndex {
		t.Errorf("expected bootstrap apply, Job completion wait, then runtime apply; indexes=%d,%d,%d", jobIndex, waitIndex, runtimeIndex)
	}
	paasctlAssertManifestApplied(t, manifest, applied)
}

func TestRejectReleaseContractMismatchesBeforePaasctlMutation(t *testing.T) {
	base := paasctlBuilderPackage(t)
	for _, defect := range []string{"checksum", "version", "source revision", "manifest image", "archive image", "positional bootstrap", "missing asset", "failed download"} {
		t.Run(defect, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range append(append([]string{}, testAssets...), "SHA256SUMS") {
				writeTestFile(t, filepath.Join(dir, name), readTestFile(t, filepath.Join(base, name)))
			}
			mode := ""
			args := []string{"install", "--yes", "--version", testVersion, "--output", "json"}
			switch defect {
			case "checksum":
				writeTestFile(t, filepath.Join(dir, "install.yaml"), append(readTestFile(t, filepath.Join(dir, "install.yaml")), '\n'))
			case "version":
				replaceTestText(t, dir, "metadata.txt", "release_version="+testVersion, "release_version=operator-v9.9.9")
			case "source revision":
				replaceTestText(t, dir, "metadata.txt", "source_revision="+testSource, "source_revision="+strings.Repeat("a", 40))
			case "manifest image":
				replaceTestText(t, dir, "install.yaml", testImage, "paas-engine/operator:"+strings.Repeat("b", 40))
			case "archive image":
				archive, _ := testDockerArchiveForSource(t, strings.Repeat("c", 40))
				writeTestFile(t, filepath.Join(dir, "operator-image.tar"), archive)
			case "positional bootstrap":
				replaceTestText(t, dir, "install.yaml", "--bootstrap-only", "bootstrap-only")
			case "missing asset":
				if err := os.Remove(filepath.Join(dir, "metadata.txt")); err != nil {
					t.Fatal("cannot remove test asset")
				}
			case "failed download":
				mode = "download-failure"
			}
			if defect != "checksum" && defect != "missing asset" && defect != "failed download" {
				rewriteTestChecksums(t, dir)
			}
			run := paasctlRun(t, dir, mode, false, args...)
			if run.exit == 0 || run.result.Status == "success" || strings.TrimSpace(run.result.Message) == "" {
				t.Errorf("%s must clearly fail, not claim success: exit=%d status=%q message=%q", defect, run.exit, run.result.Status, run.result.Message)
			}
			for _, call := range run.calls {
				if call.Mutation {
					t.Errorf("%s reached mutation before validation", defect)
				}
			}
			paasctlWantAssetAttempt(t, run.calls, "install.yaml")
			if defect != "failed download" && defect != "missing asset" {
				pattern := map[string]string{
					"checksum":             "(?i)checksum|sha.?256|digest",
					"version":              "(?i)version|identity",
					"source revision":      "(?i)source|revision|identity",
					"manifest image":       "(?i)image|manifest|identity",
					"archive image":        "(?i)image|archive|identity",
					"positional bootstrap": "(?i)bootstrap|argument|manifest",
				}[defect]
				if !regexp.MustCompile(pattern).MatchString(run.result.Message) {
					t.Errorf("%s rejection must identify the incompatible contract, not an unrelated prerequisite: %q", defect, run.result.Message)
				}
			}
		})
	}
}

func TestDiscoverExplicitPublishedOperatorVersionsWithoutGuessing(t *testing.T) {
	for _, output := range []string{"human", "json"} {
		t.Run("redirected "+output+" requires version", func(t *testing.T) {
			run := paasctlRun(t, "", "", false, "install", "--yes", "--output", output)
			if run.exit != 2 || !strings.Contains(strings.ToLower(run.stdout), "version") {
				t.Errorf("noninteractive invocation must require explicit version: exit=%d", run.exit)
			}
			for _, call := range run.calls {
				if call.Mutation || (call.Client == "curl" && strings.Contains(strings.Join(call.Args, " "), "/download/")) {
					t.Error("noninteractive execution guessed a release or mutated")
				}
			}
		})
	}
	t.Run("terminal numbered sorted published choices", func(t *testing.T) {
		run := paasctlRun(t, "", "", true, "install", "--yes", "--ingress-class", "traefik", "--network-mode", "http")
		if !run.answered || run.timedOut {
			t.Errorf("terminal did not accept a numbered release choice (answered=%t timedOut=%t)", run.answered, run.timedOut)
		}
		menu := regexp.MustCompile(`(?m)^\s*([1-9][0-9]*)[.)\]: -]+(operator-v[0-9]+\.[0-9]+\.[0-9]+)`).FindAllStringSubmatch(run.stdout, -1)
		var versions []string
		for _, match := range menu {
			versions = append(versions, match[2])
		}
		want := []string{"operator-v1.2.3", "operator-v1.9.0", "operator-v1.10.0"}
		if !reflect.DeepEqual(versions, want) {
			t.Errorf("numbered versions=%v want semantic ascending order %v", versions, want)
		}
		paasctlWantAPI(t, run.calls)
		paasctlWantAssetAttemptVersion(t, run.calls, "install.yaml", "operator-v1.9.0")
	})
	for _, mode := range []string{"empty-releases", "release-api-failure"} {
		t.Run(mode, func(t *testing.T) {
			run := paasctlRun(t, "", mode, true, "install", "--yes")
			if run.exit == 0 || run.timedOut || !regexp.MustCompile(`(?i)(release|version).*(empty|fail|unavailable|no |could not)|no .*version|cannot .*release`).MatchString(run.stdout) {
				t.Errorf("release list failure must clearly terminate without guessing: exit=%d timedOut=%t", run.exit, run.timedOut)
			}
			paasctlWantAPI(t, run.calls)
			for _, call := range run.calls {
				if call.Mutation {
					t.Error("release discovery failure mutated cluster")
				}
			}
		})
	}
}

func TestRemoveUnsupportedPackageComponents(t *testing.T) {
	root := filepath.Clean("../../../..")
	for _, path := range []string{"modules/operator/tools/lifecyclepackage", "modules/operator/tools/paasctl", ".github/workflows/operator-lifecycle-image.yml"} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("obsolete component remains: %s", path)
		}
	}
	// Exact obsolete format terms only. Kubernetes CRD vocabulary is unrelated.
	terms := []string{"schema" + "-v1", "install" + ".json", "metadata" + ".json", "package" + "-schema", "PAAS_PACKAGE_" + "SCHEMA", "operator-v0." + "2.", "fail closed until a matching " + "package is published"}
	for _, area := range []string{"paasctl.sh", "modules/operator", "docs", ".github/workflows"} {
		err := filepath.WalkDir(filepath.Join(root, area), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "bin" || entry.Name() == ".git" {
					return fs.SkipDir
				}
				return nil
			}
			body := string(readTestFile(t, path))
			for _, term := range terms {
				if strings.Contains(body, term) {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("obsolete format term %q remains in %s", term, rel)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal("cannot inspect product removal scope")
		}
	}
}

// Initial preservation checks remain independent of package download success.
// Full installed-state update/uninstall transitions belong to the next slice.
func TestPaasctlReadOnlyCommandBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		exit   int
		status string
	}{
		{"status absent", []string{"status", "--output", "json"}, 0, "success"},
		{"install plan", []string{"install", "--plan", "--version", testVersion, "--output", "json"}, 0, "success"},
		{"uninstall plan", []string{"uninstall", "--plan", "--output", "json"}, 0, "success"},
		{"update absent", []string{"update", "--plan", "--version", testVersion, "--output", "json"}, 4, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := paasctlRun(t, "", "", false, tc.args...)
			if run.exit != tc.exit || run.result.Status != tc.status {
				t.Errorf("exit/status=%d/%s want %d/%s", run.exit, run.result.Status, tc.exit, tc.status)
			}
			for _, call := range run.calls {
				if call.Mutation || call.Client != "kubectl" {
					t.Error("read-only command attempted mutation or download")
				}
			}
		})
	}
	for _, command := range []string{"install", "update", "uninstall", "status"} {
		run := paasctlRun(t, "", "", false, command, "--help")
		if run.exit != 0 || !strings.Contains(run.stdout, "Usage:") || len(run.calls) != 0 {
			t.Errorf("standalone %s help requires no external clients", command)
		}
	}
}

func paasctlArguments(t *testing.T, object map[string]any) []string {
	t.Helper()
	containers, _ := nested(object, "spec", "template", "spec", "containers").([]any)
	if len(containers) != 1 {
		t.Fatal("expected exactly one Operator container")
	}
	raw, _ := mapping(containers[0])["args"].([]any)
	var args []string
	for _, arg := range raw {
		value, ok := arg.(string)
		if !ok {
			t.Fatal("non-string Operator argument")
		}
		args = append(args, value)
	}
	return args
}

func paasctlAssertManifestApplied(t *testing.T, wanted, applied []map[string]any) {
	t.Helper()
	ids := func(objects []map[string]any) []string {
		var result []string
		for _, object := range objects {
			meta := mapping(object["metadata"])
			result = append(result, strings.Join([]string{object["kind"].(string), stringValue(meta["namespace"]), stringValue(meta["name"])}, "/"))
			if object["kind"] == "Job" || object["kind"] == "Deployment" {
				container := mapping(nested(object, "spec", "template", "spec", "containers").([]any)[0])
				if container["image"] != testImage || container["imagePullPolicy"] != "Never" {
					t.Error("CLI changed real image reference or local-archive pull policy")
				}
			}
		}
		sort.Strings(result)
		return result
	}
	if !reflect.DeepEqual(ids(wanted), ids(applied)) {
		t.Errorf("applied resources differ from real package: got %v want %v", ids(applied), ids(wanted))
	}
}

func paasctlWantDownloads(t *testing.T, calls []paasctlCall, version string) {
	t.Helper()
	var actual []string
	for _, call := range calls {
		if call.Client == "curl" {
			for _, arg := range call.Args {
				if strings.Contains(arg, "/download/") {
					actual = append(actual, arg)
				}
			}
		}
	}
	var want []string
	for _, asset := range append(append([]string{}, testAssets...), "SHA256SUMS") {
		want = append(want, "https://github.com/mirzawho/paas-engine/releases/download/"+version+"/"+asset)
	}
	sort.Strings(actual)
	sort.Strings(want)
	if !reflect.DeepEqual(actual, want) {
		t.Errorf("fixed release downloads=%v want %v", actual, want)
	}
}

func paasctlWantAssetAttempt(t *testing.T, calls []paasctlCall, asset string) {
	t.Helper()
	paasctlWantAssetAttemptVersion(t, calls, asset, testVersion)
}
func paasctlWantAssetAttemptVersion(t *testing.T, calls []paasctlCall, asset, version string) {
	t.Helper()
	want := "https://github.com/mirzawho/paas-engine/releases/download/" + version + "/" + asset
	for _, call := range calls {
		if call.Client == "curl" {
			for _, arg := range call.Args {
				if arg == want {
					return
				}
			}
		}
	}
	t.Errorf("CLI did not attempt actual package asset %s for %s", asset, version)
}
func paasctlWantAPI(t *testing.T, calls []paasctlCall) {
	t.Helper()
	for _, call := range calls {
		if call.Client == "curl" {
			for _, arg := range call.Args {
				if arg == paasctlReleaseAPI {
					return
				}
			}
		}
	}
	t.Error("CLI did not curl the fixed public release-list endpoint")
}

func stringValue(v any) string { s, _ := v.(string); return s }
