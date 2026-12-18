package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

const offlineScopeFixtureSuite = "TestRejectAggregatedRuntimeRolesBeforeScopeFixtureWrites"
const offlineScopeWorkflowSuite = "TestRequireTheOfflineScopeFixtureGuardInValidationCIWithoutRunningLiveTests"

func scopeFixtureGenericSuites() []string {
	required := append([]string{}, originalRequiredSuites...)
	required = append(required, releaseRequiredSuites...)
	required = append(required, clusterScopeRequiredSuites...)
	return append(required,
		"TestReleaseFixturesAreCoordinated",
		"TestReleaseCLIRequiresExplicitValidatedInputs",
		"TestReleaseCLIPublishesOnlyThroughFixedGitHubEndpoints",
		"TestWorkflowGuardAssertionTruthTable",
		"TestWorkflowGuardRejectsOrdinaryEvents",
		"TestRejectBrokenAdmissionPortRouting",
		"TestPublishAtomicallyPinnedTag",
		"TestPreserveFullGitSourceRevision",
		"TestParseExplicitAllNamespaceScopeWithoutWideningRestrictedSettings",
		"TestDiscoverApplicationsInNamespacesCreatedAfterManagerReadiness",
		offlineScopeWorkflowSuite,
	)
}

type scopeFixtureCommand struct {
	words []string
	after string
}

// Tokenize the literal shell commands used by the gate, without executing or
// expanding them. Quotes, escaped newlines, flag=value and flag value spellings
// are supported; shell substitutions are deliberately not trusted as literals.
func scopeFixtureCommands(script string) ([]scopeFixtureCommand, error) {
	script = strings.ReplaceAll(script, "\\\n", "")
	var commands []scopeFixtureCommand
	var words []string
	var word strings.Builder
	quote := rune(0)
	flushWord := func() {
		if word.Len() != 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	flushCommand := func(after string) {
		flushWord()
		if len(words) != 0 {
			commands = append(commands, scopeFixtureCommand{words: words, after: after})
			words = nil
		}
	}
	runes := []rune(script)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote != 0 {
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				word.WriteRune(runes[i])
			} else {
				word.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote = r
		case r == '\\' && i+1 < len(runes):
			i++
			word.WriteRune(runes[i])
		case r == '#' && word.Len() == 0:
			for i+1 < len(runes) && runes[i+1] != '\n' {
				i++
			}
		case r == '\n' || r == ';':
			flushCommand(string(r))
		case r == '|' || r == '&':
			separator := string(r)
			if i+1 < len(runes) && runes[i+1] == r {
				i++
				separator += string(r)
			}
			flushCommand(separator)
		case unicode.IsSpace(r):
			flushWord()
		default:
			word.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed shell quote")
	}
	flushCommand("")
	return commands, nil
}

func scopeFixtureGoTest(words []string) (map[string]string, []string, bool) {
	if len(words) < 3 || words[0] != "go" || words[1] != "test" {
		return nil, nil, false
	}
	flags := map[string]string{}
	var packages []string
	for i := 2; i < len(words); i++ {
		if !strings.HasPrefix(words[i], "-") {
			packages = append(packages, strings.TrimSuffix(words[i], "/"))
			continue
		}
		name, value, equals := strings.Cut(strings.TrimLeft(words[i], "-"), "=")
		if _, duplicate := flags[name]; duplicate {
			return nil, nil, false
		}
		switch name {
		case "v", "json", "failfast":
			if !equals {
				value = "true"
			}
		case "tags", "run", "list", "count", "timeout":
			if !equals {
				i++
				if i == len(words) {
					return nil, nil, false
				}
				value = words[i]
			}
		default:
			return nil, nil, false
		}
		flags[name] = value
	}
	return flags, packages, true
}

func scopeFixtureTags(value string, k3s bool) bool {
	tags := map[string]bool{}
	for _, tag := range strings.Fields(strings.ReplaceAll(value, ",", " ")) {
		tags[tag] = true
	}
	count := 1
	if k3s {
		count++
	}
	return tags["integration"] && tags["k3s"] == k3s && len(tags) == count
}

func scopeFixtureGate(command scopeFixtureCommand, next scopeFixtureCommand) map[string]bool {
	if command.after != "|" || len(next.words) < 4 || next.words[0] != "go" || next.words[1] != "run" || next.words[2] != "./tools/requiredtests" {
		return nil
	}
	required := map[string]bool{}
	for _, name := range next.words[3:] {
		required[name] = true
	}
	return required
}

func scopeFixtureMayRun(context map[string]any) bool {
	if value := context["continue-on-error"]; value != nil && value != false {
		return false
	}
	raw, exists := context["if"]
	if !exists {
		return true
	}
	if boolean, ok := raw.(bool); ok {
		return boolean
	}
	expression, ok := raw.(string)
	if !ok || expression == "" {
		return false
	}
	for _, event := range []string{"push", "pull_request", "workflow_dispatch", "workflow_call"} {
		for _, ref := range []string{"refs/heads/main", "refs/heads/feature", "refs/pull/1/merge"} {
			values := map[string]string{
				"github.event_name": event, "github.ref": ref,
				"success": "true", "failure": "false", "cancelled": "false",
			}
			if run, err := evalWorkflowGuard(expression, values); err != nil || !run {
				return false
			}
		}
	}
	return true
}

func scopeFixtureSafeEnv(context map[string]any) bool {
	for key, value := range objectMap(context["env"]) {
		key = strings.ToUpper(key)
		if key == "GOFLAGS" || strings.Contains(key, "KUBECONFIG") || strings.Contains(key, "CONTEXT") ||
			strings.HasPrefix(key, "SCOPE_") || strings.HasPrefix(key, "PHASE1_") ||
			strings.Contains(key, "TOKEN") || strings.Contains(key, "SECRET") || strings.Contains(key, "PASSWORD") ||
			strings.Contains(key, "CREDENTIAL") || strings.Contains(fmt.Sprint(value), "secrets.") {
			return false
		}
	}
	return true
}

func scopeFixtureWorkflowProblems(workflow map[string]any) []string {
	var problems []string
	generic, executions := false, 0
	for _, raw := range objectMap(workflow["jobs"]) {
		job := objectMap(raw)
		steps := workflowSteps(job)
		packaged, discovered, executed := false, false, false
		for _, step := range steps {
			script, _ := step["run"].(string)
			commands, err := scopeFixtureCommands(script)
			if err != nil {
				problems = append(problems, "workflow shell commands cannot be inspected")
				continue
			}
			if workflowUses(step["uses"], "actions/upload-artifact") && packaged && !executed {
				problems = append(problems, "artifact upload precedes the offline fixture guard")
			}
			for i, command := range commands {
				if len(command.words) >= 2 && command.words[0] == "make" && command.words[1] == "package" {
					packaged = true
				}
				flags, packages, goTest := scopeFixtureGoTest(command.words)
				if !goTest {
					continue
				}
				var next scopeFixtureCommand
				if i+1 < len(commands) {
					next = commands[i+1]
				}
				required := scopeFixtureGate(command, next)
				if flags["list"] != "" && scopeFixtureTags(flags["tags"], false) && len(packages) == 1 && packages[0] == "./..." {
					complete := true
					for _, suite := range scopeFixtureGenericSuites() {
						complete = complete && required[suite]
					}
					generic = generic || complete
				}
				if !strings.Contains(flags["tags"], "k3s") {
					continue
				}
				if !packaged {
					problems = append(problems, "offline guard runs before make package supplies pinned tools")
				}
				if !scopeFixtureMayRun(job) || !scopeFixtureMayRun(step) || !scopeFixtureSafeEnv(workflow) || !scopeFixtureSafeEnv(job) || !scopeFixtureSafeEnv(step) {
					problems = append(problems, "offline guard can be skipped, ignored, or supplied cluster credentials/configuration")
				}
				if workflowPackagePath(".", workflow, job, step, true) != "modules/operator" {
					problems = append(problems, "offline guard does not run from the Operator module")
				}
				if !scopeFixtureTags(flags["tags"], true) || len(packages) != 1 || packages[0] != "./internal/acceptance" {
					problems = append(problems, "tagged guard must target only the acceptance package with integration and k3s tags")
				}
				if regexp.MustCompile("\\$\\(|\\$\\{|\\$[A-Za-z_]|`").MatchString(script) {
					problems = append(problems, "offline step must not expand shell or workflow inputs")
				}
				if command.after == "||" || command.after == "&" || command.after == "&&" || command.after == "|" && flags["list"] == "" {
					problems = append(problems, "offline execution may be suppressed or piped away")
				}
				// The dedicated step is deliberately small: no live setup,
				// publication, credentials, or hidden shell indirection.
				errexit, pipefail := false, false
				for partIndex, part := range commands {
					if len(part.words) == 0 {
						continue
					}
					if part.words[0] == "set" {
						for j, arg := range part.words[1:] {
							if partIndex < i && strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "e") {
								errexit = true
							}
							if partIndex < i && arg == "errexit" && j > 0 && part.words[j] == "-o" {
								errexit = true
							}
							pipefail = pipefail || partIndex < i && arg == "pipefail"
							if strings.HasPrefix(arg, "+") {
								problems = append(problems, "offline guard disables shell failure handling")
							}
						}
					} else {
						partFlags, _, test := scopeFixtureGoTest(part.words)
						if test && !scopeFixtureTags(partFlags["tags"], true) {
							problems = append(problems, "offline step includes another test command without its bounded build tags")
						}
						if !test && !(len(part.words) >= 4 && part.words[0] == "go" && part.words[1] == "run" && part.words[2] == "./tools/requiredtests") {
							problems = append(problems, "offline step contains a command other than test discovery, requiredtests, or exact offline execution")
						}
					}
					if part.after == "||" || part.after == "&" {
						problems = append(problems, "offline step suppresses or backgrounds a required command")
					}
				}
				if !errexit || !pipefail {
					problems = append(problems, "offline discovery requires errexit and pipefail")
				}
				if flags["list"] != "" {
					if !required[offlineScopeFixtureSuite] || len(required) != 1 {
						problems = append(problems, "offline discovery must fail closed through requiredtests for the exact offline suite")
					} else {
						discovered = true
					}
				} else {
					executions++
					executed = true
					if !discovered || flags["run"] != "^"+offlineScopeFixtureSuite+"$" || flags["count"] != "1" {
						problems = append(problems, "offline execution requires prior discovery, count=1, and the exact anchored offline suite")
					}
				}
			}
		}
	}
	if !generic {
		problems = append(problems, "generic requiredtests gate must retain existing suites and add the offline workflow guard itself")
	}
	if executions != 1 {
		problems = append(problems, "validation CI must execute the offline scope fixture guard exactly once")
	}
	return problems
}

// TestRequireTheOfflineScopeFixtureGuardInValidationCIWithoutRunningLiveTests describes: Require the offline scope fixture guard in validation CI without running live tests
//
// E34 AC-8 correction: Operator validation workflow must discover and execute only TestRejectAggregatedRuntimeRolesBeforeScopeFixtureWrites with integration and k3s build tags, after pinned package tools are available and before artifact upload. Missing test discovery fails via requiredtests. No broad live test regex, kubeconfig credentials, cluster inputs, continue-on-error or release publication is introduced. Keep all original and existing new required suites and manual release safety unchanged. Demonstrate behavioral workflow RED while this gate is absent.
func TestRequireTheOfflineScopeFixtureGuardInValidationCIWithoutRunningLiveTests(t *testing.T) {
	for _, problem := range scopeFixtureWorkflowProblems(readTestWorkflow(t, "operator.yml")) {
		t.Error(problem)
	}
	t.Run("assertion accepts flag spelling equivalents and rejects unsafe gates", func(t *testing.T) {
		offline := "set -euo pipefail\n" +
			"go test -tags=integration,k3s -list '^" + offlineScopeFixtureSuite + "$' ./internal/acceptance | go run ./tools/requiredtests " + offlineScopeFixtureSuite + "\n" +
			"go test -tags=integration,k3s -count=1 -run '^" + offlineScopeFixtureSuite + "$' ./internal/acceptance\n"
		fixture := map[string]any{
			"defaults": map[string]any{"run": map[string]any{"working-directory": "modules/operator"}},
			"jobs": map[string]any{"validation": map[string]any{"steps": []any{
				map[string]any{"run": "go test -tags=integration -list '^Test' ./... | go run ./tools/requiredtests " + strings.Join(scopeFixtureGenericSuites(), " ")},
				map[string]any{"run": "make package"},
				map[string]any{"run": offline},
				map[string]any{"uses": "actions/upload-artifact@synthetic-pinned-action"},
			}}},
		}
		for _, script := range []string{
			offline,
			strings.NewReplacer("-tags=integration,k3s", `--tags "k3s integration"`, "-count=1", "--count 1", "-run ", "--run ", "-list ", "--list ").Replace(offline),
			strings.ReplaceAll(offline, "set -euo pipefail", "set -o errexit -o nounset -o pipefail"),
		} {
			workflowSteps(objectMap(objectMap(fixture["jobs"])["validation"]))[2]["run"] = script
			if problems := scopeFixtureWorkflowProblems(fixture); len(problems) != 0 {
				t.Fatalf("safe equivalent offline gate rejected: %v", problems)
			}
		}
		workflowSteps(objectMap(objectMap(fixture["jobs"])["validation"]))[2]["run"] = offline
		for _, defect := range []string{
			"broad live filter", "missing count", "cached count", "missing k3s tag", "broad package", "missing discovery",
			"no pipefail", "no errexit", "late errexit", "ignored failure", "cluster environment", "conditional skip", "boolean skip", "branch skip", "continue on error",
			"before package", "after upload", "missing generic suite", "missing workflow suite", "extra live command", "extra untagged test", "shell substitution",
		} {
			t.Run(defect, func(t *testing.T) {
				var mutated map[string]any
				if err := json.Unmarshal(testJSON(t, fixture), &mutated); err != nil {
					t.Fatal("could not clone synthetic workflow")
				}
				job := objectMap(objectMap(mutated["jobs"])["validation"])
				steps := workflowSteps(job)
				script := offline
				switch defect {
				case "broad live filter":
					script = strings.ReplaceAll(script, "^"+offlineScopeFixtureSuite+"$", "^Test")
				case "missing count":
					script = strings.ReplaceAll(script, "-count=1 ", "")
				case "cached count":
					script = strings.ReplaceAll(script, "-count=1", "-count=2")
				case "missing k3s tag":
					script = strings.ReplaceAll(script, "integration,k3s", "integration")
				case "broad package":
					script = strings.ReplaceAll(script, "./internal/acceptance", "./...")
				case "missing discovery":
					lines := strings.Split(script, "\n")
					script = lines[0] + "\n" + lines[2]
				case "no pipefail":
					script = strings.ReplaceAll(script, "set -euo pipefail", "set -eu")
				case "no errexit":
					script = strings.ReplaceAll(script, "set -euo pipefail", "set -uo pipefail")
				case "late errexit":
					script = strings.ReplaceAll(script, "set -euo pipefail\n", "")
					script += "set -euo pipefail\n"
				case "ignored failure":
					script += "go test -tags=integration,k3s -count=1 -run '^" + offlineScopeFixtureSuite + "$' ./internal/acceptance || true"
				case "cluster environment":
					steps[2]["env"] = map[string]any{"SCOPE_KUBECONFIG": "synthetic-not-used"}
				case "conditional skip":
					steps[2]["if"] = "false"
				case "boolean skip":
					steps[2]["if"] = false
				case "branch skip":
					steps[2]["if"] = "github.ref == 'refs/heads/main'"
				case "continue on error":
					steps[2]["continue-on-error"] = true
				case "before package":
					job["steps"] = []any{steps[0], steps[2], steps[1], steps[3]}
				case "after upload":
					job["steps"] = []any{steps[0], steps[1], steps[3], steps[2]}
				case "missing generic suite":
					steps[0]["run"] = strings.ReplaceAll(steps[0]["run"].(string), "TestPublishAtomicallyPinnedTag", "")
				case "missing workflow suite":
					steps[0]["run"] = strings.ReplaceAll(steps[0]["run"].(string), offlineScopeWorkflowSuite, "")
				case "extra live command":
					script += "kubectl get namespaces\n"
				case "extra untagged test":
					script += "go test ./...\n"
				case "shell substitution":
					script = strings.ReplaceAll(script, "-count=1", "-count=1 -timeout=$(synthetic-command)")
				}
				steps[2]["run"] = script
				if problems := scopeFixtureWorkflowProblems(mutated); len(problems) == 0 {
					t.Error("unsafe or incomplete workflow fixture accepted")
				}
			})
		}
	})
}
