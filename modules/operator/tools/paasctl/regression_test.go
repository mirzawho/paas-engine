package paasctl

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

// F1: replica counts alone cannot make an already-deleting Deployment ready.
func TestTerminatingDeploymentIsNotReady(t *testing.T) {
	run := runCLI(t, scenario{installation: "terminating"}, "status", "--output=json")
	run.wantExit(t, 5)
	run.assertReadOnly(t)
	run.assertPinnedContext(t, true)
	result := run.result(t, "status", "status")
	if result.Status != "error" {
		t.Errorf("terminating Deployment status = %q, want error", result.Status)
	}
	if installationState(t, result.Data) != "installed" {
		t.Error("termination must not erase the discovered installation")
	}
	if readinessIsReady(t, result.Data["readiness"]) {
		t.Error("otherwise-ready but terminating Deployment was reported ready")
	}
	requireValue(t, result.Data["installedVersion"], "operator-v1.2.3", "terminating installed version")
}

// F2: Application namespace is a DNS1123 label; name is a DNS1123 subdomain,
// which Kubernetes does not constrain to 63 characters per component.
func TestApplicationSelectionsUseExactKubernetesNameBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, namespace, application string
		valid                        bool
	}{
		{"namespace-63", strings.Repeat("a", 63), "one", true},
		{"single-label-name-253", "demo", strings.Repeat("b", 253), true},
		{"subdomain-name-253", "demo", strings.Repeat("a", 125) + "." + strings.Repeat("b", 127), true},
		{"combined-maxima", strings.Repeat("a", 63), strings.Repeat("b", 253), true},
		{"namespace-64", strings.Repeat("a", 64), "one", false},
		{"name-254", "demo", strings.Repeat("b", 254), false},
		{"empty-namespace", "", "one", false},
		{"empty-name", "demo", "", false},
		{"empty-subdomain-segment", "demo", "a..b", false},
		{"subdomain-label-leading-hyphen", "demo", "a.-b", false},
		{"subdomain-label-trailing-hyphen", "demo", "a-.b", false},
		{"subdomain-leading-dot", "demo", ".a", false},
		{"subdomain-trailing-dot", "demo", "a.", false},
		{"dotted-namespace", "demo.other", "one", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Validate the boundary controls against the existing Kubernetes helper,
			// rather than inventing an additional per-label name length rule.
			valid := len(validation.IsDNS1123Label(tc.namespace)) == 0 &&
				len(validation.IsDNS1123Subdomain(tc.application)) == 0
			if valid != tc.valid {
				t.Fatal("test fixture disagrees with Kubernetes namespace/name semantics")
			}
			target := tc.namespace + "/" + tc.application
			run := runCLI(t, scenario{installation: "installed"}, "uninstall", "--plan",
				"--remove-applications", "--application="+target, "--output=json")
			run.assertReadOnly(t)
			result := run.result(t, "uninstall", "plan")
			if tc.valid {
				run.wantExit(t, 0)
				run.assertPinnedContext(t, true)
				if result.Status != "success" {
					t.Errorf("valid selector status = %q, want success", result.Status)
				}
				changes, _ := json.Marshal(result.Changes)
				if !strings.Contains(string(changes), target) {
					t.Error("valid boundary selection was not preserved in intended changes")
				}
			} else {
				run.wantExit(t, 2)
				if result.Status != "error" {
					t.Errorf("invalid selector status = %q, want error", result.Status)
				}
				if len(run.calls) != 0 {
					t.Error("syntactically invalid Application selector must fail before clients")
				}
			}
		})
	}
}

// F3: supported help forms stay standalone, but do not swallow trailing input.
func TestHelpRejectsUnsupportedTrailingArguments(t *testing.T) {
	for _, args := range [][]string{
		{"help", "install", "--unexpected"},
		{"help", "status", "extra"},
		{"help", "install", "update"},
		{"--help", "install", "--unexpected"},
		{"help", "help", "extra"},
		{"install", "--help", "--unexpected"},
		{"status", "--help", "extra"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			run := runCLI(t, scenario{context: "missing"}, args...)
			run.wantExit(t, 2)
			if len(run.calls) != 0 {
				t.Error("invalid help invocation attempted client operations")
			}
		})
	}
	for _, command := range []string{"install", "update", "uninstall", "status"} {
		t.Run("valid-help-"+command, func(t *testing.T) {
			run := runCLI(t, scenario{context: "missing", ingress: "forbidden"}, "help", command)
			run.wantExit(t, 0)
			if len(run.calls) != 0 || !strings.Contains(run.stdout, command) {
				t.Error("valid help COMMAND must remain standalone and useful")
			}
		})
	}
}

// F4: missing release selection is an incomplete discovery plan, not syntax
// failure. Safe independent discovery must accumulate all unresolved choices.
func TestIncompleteInstallPlansStillDiscoverAvailableInputs(t *testing.T) {
	for _, tc := range []struct{ name, ingress, selected string }{
		{"one-automatic", "one", ""},
		{"many-one-default", "many", ""},
		{"many-explicit", "many", "edge-other"},
	} {
		for _, yes := range []bool{false, true} {
			name := tc.name
			if yes {
				name += "-yes"
			}
			t.Run(name, func(t *testing.T) {
				args := []string{"install", "--plan", "--output=json"}
				if yes {
					args = append(args, "--yes")
				}
				if tc.selected != "" {
					args = append(args, "--ingress-class", tc.selected)
				}
				run := runCLI(t, scenario{ingress: tc.ingress}, args...)
				run.wantExit(t, 2)
				run.assertReadOnly(t)
				run.assertPinnedContext(t, true)
				result := run.result(t, "install", "plan")
				if result.Status != "incomplete" || result.Context != syntheticContext {
					t.Errorf("incomplete discovery plan: status=%q context=%q", result.Status, result.Context)
				}
				if !containsInput(result.Missing, "version") || containsInput(result.Missing, "yes") {
					t.Errorf("plan missing inputs = %v, want unresolved version and no execution confirmation", result.Missing)
				}
				if installationState(t, result.Data) != "absent" {
					t.Error("incomplete plan must still report the actual installation state")
				}
				requireValue(t, result.Data["ingressClasses"], "edge-main", "discovered class")
				requireValue(t, result.Data["ingressClasses"], "traefik.io/ingress-controller", "discovered controller")
				requireValue(t, result.Data["configuration"], "http", "known default network")
				ambiguous := tc.ingress == "many" && tc.selected == ""
				if containsInput(result.Missing, "ingress-class") != ambiguous {
					t.Errorf("missing choices = %v; ambiguous=%v", result.Missing, ambiguous)
				}
				missingCount := 1
				if ambiguous {
					missingCount++
				}
				if len(result.Missing) != missingCount {
					t.Errorf("missing choices = %v, want only the independently unresolved inputs", result.Missing)
				}
				if tc.ingress == "many" {
					requireValue(t, result.Data["ingressClasses"], "edge-other", "alternative class")
				}
				if ambiguous {
					var config map[string]any
					_ = json.Unmarshal(result.Data["configuration"], &config)
					if value := config["ingressClass"]; value != nil && value != "" {
						t.Error("default annotation/--yes must not resolve ambiguous ingress selection")
					}
				} else {
					selected := tc.selected
					if selected == "" {
						selected = "edge-main"
					}
					requireValue(t, result.Data["configuration"], selected, "resolved ingress selection")
				}
				if value := result.Data["targetVersion"]; len(value) > 0 && string(value) != `""` && string(value) != "null" {
					t.Errorf("incomplete plan guessed a target version: %s", value)
				}
				if len(result.CompletedStages) != 0 || result.FailedStage != "" {
					t.Error("incomplete read-only plan claims lifecycle execution stages")
				}
			})
		}
	}
	t.Run("syntax-error-still-precedes-discovery", func(t *testing.T) {
		run := runCLI(t, scenario{ingress: "many"}, "install", "--plan", "--timeout=0", "--output=json")
		run.wantExit(t, 2)
		result := run.result(t, "install", "plan")
		if result.Status != "error" || len(run.calls) != 0 {
			t.Error("syntax-invalid plan must fail before clients, not become a discovery plan")
		}
	})
}

// F5: bounded reads of known cluster identities must distinguish remnants,
// access failures and foreign collisions from true/preserved absence.
func TestStatusDiscoversKnownClusterScopedRemnants(t *testing.T) {
	for _, tc := range []struct{ installation, kind string }{
		{"orphan-role", "ClusterRole"},
		{"orphan-binding", "ClusterRoleBinding"},
		{"orphan-webhook", "ValidatingWebhookConfiguration"},
		{"foreign-role", "ClusterRole"},
		{"foreign-binding", "ClusterRoleBinding"},
		{"foreign-webhook", "ValidatingWebhookConfiguration"},
	} {
		t.Run(tc.installation, func(t *testing.T) {
			run := runCLI(t, scenario{installation: tc.installation}, "status", "--output=json")
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			assertResourceQueried(t, run, tc.kind)
			result := run.result(t, "status", "status")
			state := installationState(t, result.Data)
			if strings.HasPrefix(tc.installation, "foreign-") {
				run.wantExit(t, 4)
				if state != "conflict" {
					t.Errorf("foreign known identity state = %q, want conflict", state)
				}
			} else {
				// Generic stage labels are not a complete ownership proof. Either
				// conservative partial or unattributed conflict is acceptable.
				switch state {
				case "partial":
					run.wantExit(t, 5)
				case "conflict":
					run.wantExit(t, 4)
				default:
					t.Errorf("known cluster remnant state = %q, want partial/conflict", state)
				}
			}
			if result.Status != "error" || run.exit == 0 || readinessIsReady(t, result.Data["readiness"]) {
				t.Error("orphan/collision must be an explained non-ready error, not complete absence")
			}
		})
	}
	for _, kind := range []string{"ClusterRole", "ClusterRoleBinding", "ValidatingWebhookConfiguration"} {
		t.Run("forbidden-"+kind, func(t *testing.T) {
			run := runCLI(t, scenario{installation: "retained-only", forbiddenKind: kind}, "status", "--output=json")
			run.wantExit(t, 3)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			assertResourceQueried(t, run, kind)
			result := run.result(t, "status", "status")
			if result.Status != "error" || !strings.Contains(strings.ToLower(result.Message), "forbidden") {
				t.Error("denied known-resource read must be discovery error, not absent/empty-list success")
			}
		})
	}
	for _, state := range []string{"absent", "retained-only", "unrelated-cluster-resources"} {
		t.Run("absence-control-"+state, func(t *testing.T) {
			run := runCLI(t, scenario{installation: state}, "status", "--output=json")
			run.wantExit(t, 0)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			result := run.result(t, "status", "status")
			if result.Status != "success" || installationState(t, result.Data) != "absent" || readinessIsReady(t, result.Data["readiness"]) {
				t.Error("retained APIs/namespaces or unrelated cluster resources alone must not be partial")
			}
		})
	}
}

func assertResourceQueried(t *testing.T, run cliRun, kind string) {
	t.Helper()
	for _, call := range run.calls {
		words := kubectlWords(call.Args)
		if call.Client != "kubectl" || len(words) < 2 || words[0] != "get" {
			continue
		}
		for _, resource := range strings.Split(words[1], ",") {
			if canonicalKind(strings.SplitN(resource, "/", 2)[0]) == kind {
				return // named GET or a bounded combined GET both work
			}
		}
	}
	t.Errorf("discovery did not query relevant known resource kind %s", kind)
}

// Validate new fake states independently, including named GET support and strict
// kind filtering. This test never invokes the production CLI or a real client.
func TestPaasctlRegressionFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, state, forbidden, kind, nameArg string
	}{
		{"named-role", "orphan-role", "", "ClusterRole", "operator-bootstrap"},
		{"named-binding", "orphan-binding", "", "ClusterRoleBinding", "operator-bootstrap"},
		{"named-webhook", "orphan-webhook", "", "ValidatingWebhookConfiguration", "operator-validating-webhook"},
		{"retained-only", "retained-only", "", "Namespace", "paas-system"},
		{"terminating", "terminating", "", "Deployment", "operator"},
		{"role-forbidden", "retained-only", "ClusterRole", "ClusterRole", "operator-bootstrap"},
		{"binding-forbidden", "retained-only", "ClusterRoleBinding", "ClusterRoleBinding", "operator-bootstrap"},
		{"webhook-forbidden", "retained-only", "ValidatingWebhookConfiguration", "ValidatingWebhookConfiguration", "operator-validating-webhook"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--context", syntheticContext, "get", tc.kind, tc.nameArg, "-o", "json", "--ignore-not-found"}
			run := runFakeQuery(t, scenario{installation: tc.state, forbiddenKind: tc.forbidden}, args)
			if tc.forbidden != "" {
				run.wantExit(t, 1)
				if !strings.Contains(run.stderr, "Forbidden") {
					t.Error("fixture read denial was not retained")
				}
				return
			}
			run.wantExit(t, 0)
			var value map[string]any
			if err := json.Unmarshal([]byte(run.stdout), &value); err != nil || value["kind"] != tc.kind {
				t.Fatal("named GET did not return exactly the requested real Kubernetes kind")
			}
			meta := value["metadata"].(map[string]any)
			if meta["name"] != tc.nameArg {
				t.Error("named GET returned a different resource")
			}
			if tc.state == "terminating" && (meta["deletionTimestamp"] == nil || meta["finalizers"] == nil) {
				t.Error("termination fixture lacks deletion state")
			}
		})
	}
	t.Run("no-cross-kind-leak", func(t *testing.T) {
		run := runFakeQuery(t, scenario{installation: "orphan-role"},
			[]string{"--context", syntheticContext, "get", "deployments,configmaps,serviceaccounts,services,jobs,roles,rolebindings", "-n", "paas-system", "-o", "json"})
		run.wantExit(t, 0)
		var list struct{ Items []map[string]any }
		if json.Unmarshal([]byte(run.stdout), &list) != nil || len(list.Items) != 0 {
			t.Error("namespaced queries leaked cluster-scoped orphan/preserved resources")
		}
	})
	t.Run("unrelated-resources-not-returned-for-known-name", func(t *testing.T) {
		run := runFakeQuery(t, scenario{installation: "unrelated-cluster-resources"},
			[]string{"--context", syntheticContext, "get", "clusterrole/operator-bootstrap", "--ignore-not-found", "-o", "json"})
		run.wantExit(t, 0)
		if run.stdout != "" {
			t.Error("named known-identity GET leaked unrelated resources")
		}
	})
}

func runFakeQuery(t *testing.T, fixture scenario, args []string) cliRun {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("cannot locate fake-client executable")
	}
	log := filepath.Join(t.TempDir(), "operations.jsonl")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, append([]string{"-test.run=^TestPaasctlFakeClient$", "--", "kubectl"}, args...)...)
	cmd.Env = []string{
		"PAASCTL_TEST_HELPER=1", "PAASCTL_TEST_LOG=" + log,
		"PAASCTL_TEST_INSTALLATION=" + fixture.installation, "PAASCTL_TEST_FORBIDDEN_KIND=" + fixture.forbiddenKind,
	}
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	run := cliRun{}
	if err := cmd.Run(); err != nil {
		var status *exec.ExitError
		if !errors.As(err, &status) {
			t.Fatal("fake-client subprocess failed to execute")
		}
		run.exit = status.ExitCode()
	}
	run.stdout, run.stderr = stdout.String(), stderr.String()
	data, err := os.ReadFile(log)
	var call clientCall
	if err != nil || json.Unmarshal(data, &call) != nil || call.Client != "kubectl" || mustJSON(call.Args) != mustJSON(args) {
		t.Fatal("fake-client recorder did not preserve exact attempted operation")
	}
	run.calls = []clientCall{call}
	return run
}
