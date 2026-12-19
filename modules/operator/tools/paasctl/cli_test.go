package paasctl

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestHelpIsStandaloneForEveryLifecycleCommand describes: Help is standalone for every lifecycle command
//
// Invoke root help, --help and install/update/uninstall/status --help using Bash with stdin closed and fake clients that record every invocation. Require command-specific documented inputs, defaults/discovery, noninteractive usage, output schema and errors. Help succeeds with no kubectl/network call. Root help directs agents to command --help and --plan.
func TestHelpIsStandaloneForEveryLifecycleCommand(t *testing.T) {
	for _, command := range []string{"help", "--help", "install", "update", "uninstall", "status"} {
		t.Run(command, func(t *testing.T) {
			args := []string{command}
			if command != "help" && command != "--help" {
				args = append(args, "--help")
			}
			run := runCLI(t, scenario{context: "missing", ingress: "forbidden"}, args...)
			run.wantExit(t, 0)
			if len(run.calls) != 0 {
				t.Errorf("standalone help attempted client operations: %v", run.calls)
			}
			text := run.stdout + run.stderr
			if strings.ContainsRune(text, '\x1b') {
				t.Error("redirected help contains ANSI decoration")
			}
			terms := []string{"--output", "json", "human", "--no-color"}
			switch command {
			case "help", "--help":
				terms = append(terms, "install", "update", "uninstall", "status", "--help", "--plan")
				lower := strings.ToLower(text)
				if !strings.Contains(lower, "agent") && !strings.Contains(lower, "automation") {
					t.Error("root help must direct AI agents/automation to command --help and --plan")
				}
			case "install", "update":
				terms = append(terms, command, "--version", "operator-v", "--plan", "--yes",
					"--ingress-class", "--network-mode", "http", "traefik-https", "--traefik-http-entrypoint",
					"--traefik-https-entrypoint", "--traefik-certificate-resolver", "web", "websecure",
					"letsencrypt", "63", "--timeout", "120")
			case "uninstall":
				terms = append(terms, command, "--plan", "--yes", "--remove-applications", "--application", "--timeout", "120")
			case "status":
				terms = append(terms, command, "context")
			}
			for _, term := range terms {
				if !strings.Contains(strings.ToLower(text), strings.ToLower(term)) {
					t.Errorf("help does not document %q", term)
				}
			}
			// The schema/error reference may live in root help rather than be repeated.
			if command == "help" || command == "--help" {
				for _, term := range []string{"schemaVersion", "missing", "failedStage", "130"} {
					if !strings.Contains(strings.ToLower(text), strings.ToLower(term)) {
						t.Errorf("root help lacks machine-use documentation for %q", term)
					}
				}
				lower := strings.ReplaceAll(strings.ToLower(text), "non-interactive", "noninteractive")
				if !strings.Contains(lower, "noninteractive") {
					t.Error("root help lacks noninteractive-use guidance")
				}
			}
		})
	}
}

// TestParsingAndMissingAutomationInputsAreBounded describes: Parsing and missing automation inputs are bounded
//
// Unknown commands/options, missing flag values, invalid output/network/timeout values and incompatible destructive options fail with documented nonzero exit codes before mutation. A redirected-stdin install with missing required choices must finish promptly and identify each missing input, not prompt, hang, or infer ambiguous selections from --yes. JSON output is exactly one valid object without decorative bytes.
func TestParsingAndMissingAutomationInputsAreBounded(t *testing.T) {
	invalid := []struct {
		name string
		args []string
	}{
		{"unknown-command", []string{"destroy"}},
		{"unknown-option", []string{"install", "--wat"}},
		{"missing-version-value", []string{"install", "--version"}},
		{"flag-is-not-a-value", []string{"install", "--version", "--yes"}},
		{"missing-output-value", []string{"status", "--output"}},
		{"invalid-output", []string{"status", "--output", "yaml"}},
		{"invalid-network", []string{"install", "--network-mode", "magic"}},
		{"empty-network", []string{"install", "--network-mode", ""}},
		{"empty-equals-network", []string{"install", "--network-mode="}},
		{"legacy-network-name", []string{"install", "--network", "http"}},
		{"legacy-entrypoint-name", []string{"install", "--http-entrypoint", "web"}},
		{"empty-entrypoint", []string{"install", "--network-mode", "traefik-https", "--traefik-http-entrypoint", ""}},
		{"empty-https-entrypoint", []string{"install", "--network-mode", "traefik-https", "--traefik-https-entrypoint", ""}},
		{"empty-resolver", []string{"install", "--network-mode", "traefik-https", "--traefik-certificate-resolver", ""}},
		{"http-empty-identifier", []string{"install", "--network-mode", "http", "--traefik-http-entrypoint", ""}},
		{"missing-resolver-value", []string{"install", "--network-mode", "traefik-https", "--traefik-certificate-resolver"}},
		{"unsafe-entrypoint", []string{"install", "--network-mode", "traefik-https", "--traefik-http-entrypoint", "web/other"}},
		{"entrypoint-starts-with-punctuation", []string{"install", "--network-mode", "traefik-https", "--traefik-https-entrypoint", "_tls"}},
		{"unsafe-resolver", []string{"install", "--network-mode", "traefik-https", "--traefik-certificate-resolver", "resolver name"}},
		{"non-ascii-resolver", []string{"install", "--network-mode", "traefik-https", "--traefik-certificate-resolver", "ré solver"}},
		{"http-entrypoint-64-characters", []string{"install", "--network-mode", "traefik-https", "--traefik-http-entrypoint", strings.Repeat("a", 64)}},
		{"https-entrypoint-64-characters", []string{"install", "--network-mode", "traefik-https", "--traefik-https-entrypoint", strings.Repeat("b", 64)}},
		{"resolver-64-characters", []string{"install", "--network-mode", "traefik-https", "--traefik-certificate-resolver", strings.Repeat("c", 64)}},
		{"same-entrypoints", []string{"install", "--network-mode", "traefik-https", "--traefik-http-entrypoint", "same", "--traefik-https-entrypoint", "same"}},
		{"http-rejects-nondefault-resolver", []string{"install", "--network-mode", "http", "--traefik-certificate-resolver", "custom-resolver"}},
		{"http-rejects-nondefault-http-entrypoint", []string{"install", "--network-mode", "http", "--traefik-http-entrypoint", "custom-http"}},
		{"http-rejects-nondefault-https-entrypoint", []string{"install", "--traefik-https-entrypoint", "custom-https"}},
		{"invalid-version", []string{"install", "--version", "v1.2.3"}},
		{"version-not-release", []string{"install", "--version", "operator-v1.2"}},
		{"timeout-zero", []string{"install", "--timeout", "0"}},
		{"timeout-negative", []string{"install", "--timeout", "-1"}},
		{"timeout-fraction", []string{"install", "--timeout", "1.5"}},
		{"timeout-nonnumeric", []string{"install", "--timeout", "soon"}},
		{"timeout-missing", []string{"install", "--timeout"}},
		{"status-version", []string{"status", "--version", "operator-v1.2.3"}},
		{"status-destructive", []string{"status", "--remove-applications"}},
		{"install-destructive", []string{"install", "--remove-applications"}},
		{"update-application", []string{"update", "--application", "demo/one"}},
		{"uninstall-version", []string{"uninstall", "--version", "operator-v1.2.3"}},
		{"application-without-removal", []string{"uninstall", "--application", "demo/one"}},
		{"application-not-namespaced", []string{"uninstall", "--remove-applications", "--application", "one"}},
		{"application-missing-name", []string{"uninstall", "--remove-applications", "--application", "demo/"}},
		{"application-too-many-segments", []string{"uninstall", "--remove-applications", "--application", "a/b/c"}},
		{"unexpected-positional", []string{"install", "extra"}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			run := runCLI(t, scenario{}, tc.args...)
			run.wantExit(t, 2)
			run.assertReadOnly(t)
			if strings.TrimSpace(run.stdout+run.stderr) == "" {
				t.Error("invalid input must explain its rejection")
			}
		})
	}
	for _, tc := range []struct {
		name    string
		args    []string
		missing []string
	}{
		{"install-missing-version-and-confirmation", []string{"install", "--output", "json"}, []string{"version", "yes"}},
		{"yes-does-not-choose-version", []string{"install", "--yes", "--output", "json"}, []string{"version"}},
		{"complete-input-still-needs-confirmation", []string{"install", "--version", "operator-v1.2.3", "--output", "json"}, []string{"yes"}},
		{"update-needs-confirmation", []string{"update", "--version", "operator-v1.2.4", "--output", "json"}, []string{"yes"}},
		{"uninstall-needs-confirmation", []string{"uninstall", "--output", "json"}, []string{"yes"}},
		{"plan-needs-version-not-confirmation", []string{"install", "--plan", "--output", "json"}, []string{"version"}},
		{"removal-needs-explicit-targets", []string{"uninstall", "--plan", "--remove-applications", "--output", "json"}, []string{"application"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := "absent"
			if tc.args[0] != "install" {
				state = "installed"
			}
			run := runCLI(t, scenario{installation: state}, tc.args...)
			run.wantExit(t, 2)
			run.assertReadOnly(t)
			result := run.result(t, tc.args[0], modeFor(tc.args))
			if result.Status != "incomplete" {
				t.Errorf("missing inputs: status = %q, want incomplete", result.Status)
			}
			for _, name := range tc.missing {
				if !containsInput(result.Missing, name) {
					t.Errorf("missing inputs = %v, want %s", result.Missing, name)
				}
			}
			if containsArg(tc.args, "--plan") && containsInput(result.Missing, "yes") {
				t.Error("a read-only plan must not require execution confirmation")
			}
		})
	}
	t.Run("invalid-input-machine-error", func(t *testing.T) {
		run := runCLI(t, scenario{}, "install", "--output", "json", "--timeout", "0")
		run.wantExit(t, 2)
		run.assertReadOnly(t)
		if result := run.result(t, "install", "execute"); result.Status != "error" {
			t.Errorf("invalid timeout status = %q, want error", result.Status)
		}
	})
}

// TestDiscoveryPinsContextAndDistinguishesIngressOutcomes describes: Discovery pins context and distinguishes ingress outcomes
//
// A fake kubectl supplies current context and a discovered installation. Plans pin that context explicitly for every subsequent call without changing kubeconfig. Cover one IngressClass auto-selected, multiple classes requiring explicit choice even when one is default, zero classes a missing prerequisite, forbidden read an actual read failure rather than an empty list, and missing/invalid context distinct failures. Identify controller from spec.controller, never class name. Test plain HTTP and Traefik HTTPS network choices. No fake-client attempted mutation is allowed.
func TestDiscoveryPinsContextAndDistinguishesIngressOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, ingress, network, selected string
		exit                             int
		status                           string
	}{
		{"one-http-default", "one", "", "", 0, "success"},
		{"one-explicit-http", "one", "http", "", 0, "success"},
		{"one-traefik-https", "one", "traefik-https", "", 0, "success"},
		{"many-with-default-still-ambiguous", "many", "", "", 2, "incomplete"},
		{"many-explicit-selection", "many", "", "edge-main", 0, "success"},
		{"no-classes", "none", "", "", 3, "error"},
		{"forbidden-classes", "forbidden", "", "", 3, "error"},
		{"class-name-does-not-prove-traefik", "misleading", "traefik-https", "traefik", 3, "error"},
		{"explicit-nonexistent-class", "one", "", "not-present", 2, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"install", "--plan", "--yes", "--version", "operator-v1.2.3", "--output", "json"}
			if tc.network != "" {
				args = append(args, "--network-mode", tc.network)
			}
			if tc.selected != "" {
				args = append(args, "--ingress-class", tc.selected)
			}
			run := runCLI(t, scenario{ingress: tc.ingress}, args...)
			run.wantExit(t, tc.exit)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			result := run.result(t, "install", "plan")
			if result.Status != tc.status {
				t.Errorf("status = %q, want %q", result.Status, tc.status)
			}
			if tc.ingress == "many" {
				for _, name := range []string{"edge-main", "edge-other"} {
					requireValue(t, result.Data["ingressClasses"], name, "ingressClasses")
				}
				if tc.selected == "" && !containsInput(result.Missing, "ingress-class") {
					t.Errorf("ambiguous choices not identified in missing: %v", result.Missing)
				}
			}
			if tc.exit == 0 {
				requireValue(t, result.Data["ingressClasses"], "traefik.io/ingress-controller", "controller identity")
				requireValue(t, result.Data["configuration"], "edge-main", "selected class")
				network := tc.network
				if network == "" {
					network = "http"
				}
				requireValue(t, result.Data["configuration"], network, "selected network")
				if network == "traefik-https" {
					for _, value := range []string{"web", "websecure", "letsencrypt"} {
						requireValue(t, result.Data["configuration"], value, "HTTPS defaults")
					}
					// A configured name is not evidence that Traefik has that resolver.
					if strings.Contains(strings.ToLower(result.Message), "resolver verified") {
						t.Error("plan claims resolver existence without evidence")
					}
				}
			}
			if tc.ingress == "forbidden" && !strings.Contains(strings.ToLower(result.Message+run.stderr), "forbidden") {
				t.Error("forbidden read must retain the error detail, not become zero classes")
			}
			if tc.ingress == "none" && !strings.Contains(strings.ToLower(result.Message), "ingress") {
				t.Error("zero-class prerequisite failure must identify ingress")
			}
		})
	}
	for _, state := range []string{"missing", "invalid"} {
		t.Run(state+"-context", func(t *testing.T) {
			run := runCLI(t, scenario{context: state}, "install", "--plan", "--version", "operator-v1.2.3", "--output", "json")
			run.wantExit(t, 3)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, state == "invalid")
			result := run.result(t, "install", "plan")
			if result.Status != "error" || !strings.Contains(strings.ToLower(result.Message), "context") {
				t.Errorf("context discovery failure must be an explained error: status=%q message=%q", result.Status, result.Message)
			}
			if state == "missing" && result.Context != "" {
				t.Errorf("missing context reported as %q", result.Context)
			}
			if state == "invalid" && !strings.Contains(strings.ToLower(result.Message+run.stderr), "invalid") {
				t.Error("invalid selected context is not distinguished from no selected context")
			}
		})
	}
	t.Run("explicit-https-values", func(t *testing.T) {
		run := runCLI(t, scenario{}, "install", "--plan", "--version", "operator-v1.2.3",
			"--network-mode=traefik-https", "--traefik-http-entrypoint=public_http", "--traefik-https-entrypoint=public-tls",
			"--traefik-certificate-resolver=1synthetic-acme", "--timeout=17", "--output=json")
		run.wantExit(t, 0)
		run.assertReadOnly(t)
		run.assertPinnedContext(t, true)
		result := run.result(t, "install", "plan")
		for _, value := range []string{"public_http", "public-tls", "1synthetic-acme"} {
			requireValue(t, result.Data["configuration"], value, "explicit HTTPS configuration")
		}
	})
	for _, mode := range []string{"implicit", "explicit"} {
		t.Run("http-accepts-explicit-defaults-"+mode, func(t *testing.T) {
			args := []string{"install", "--plan", "--version", "operator-v1.2.3", "--output", "json",
				"--traefik-http-entrypoint=web", "--traefik-https-entrypoint=websecure",
				"--traefik-certificate-resolver=letsencrypt"}
			if mode == "explicit" {
				args = append(args, "--network-mode=http")
			}
			run := runCLI(t, scenario{}, args...)
			run.wantExit(t, 0)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			result := run.result(t, "install", "plan")
			if result.Status != "success" {
				t.Errorf("HTTP with explicit defaults: status = %q, want success", result.Status)
			}
			requireValue(t, result.Data["configuration"], "http", "HTTP mode with harmless defaults")
		})
	}
	for _, length := range []int{1, 63} {
		t.Run(fmt.Sprintf("traefik-identifier-length-%d", length), func(t *testing.T) {
			http, https, resolver := strings.Repeat("a", length), strings.Repeat("b", length), strings.Repeat("c", length)
			run := runCLI(t, scenario{}, "install", "--plan", "--version", "operator-v1.2.3", "--output=json",
				"--network-mode=traefik-https", "--traefik-http-entrypoint="+http,
				"--traefik-https-entrypoint="+https, "--traefik-certificate-resolver="+resolver)
			run.wantExit(t, 0)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			result := run.result(t, "install", "plan")
			if result.Status != "success" {
				t.Errorf("valid identifier boundary: status = %q, want success", result.Status)
			}
			for _, value := range []string{http, https, resolver} {
				requireValue(t, result.Data["configuration"], value, "identifier preserved at valid length boundary")
			}
		})
	}
}

// TestPlanAndStatusNeverAttemptMutations describes: Plan and status never attempt mutations
//
// For install/update/uninstall --plan and status in plain and JSON mode, fake kubectl and download clients record calls; assert no create/apply/patch/delete/scale/rollout-restart, no global kubeconfig mutations and no writes to cluster. Existing compatible/partial/unowned installation states are distinguished. --plan exposes detected values, choices, missing inputs, intended changes and selected destructive targets without execution confirmation bypassing ambiguity. Status reports actual version/readiness, not a fixed success string.
func TestPlanAndStatusNeverAttemptMutations(t *testing.T) {
	t.Run("default-output-is-human", func(t *testing.T) {
		run := runCLI(t, scenario{installation: "installed"}, "status")
		run.wantExit(t, 0)
		run.assertReadOnly(t)
		run.assertPinnedContext(t, true)
		if !strings.Contains(run.stdout, "1.2.3") || json.Valid([]byte(run.stdout)) {
			t.Error("default status output must be useful human text, not JSON")
		}
	})
	for _, command := range []string{"install", "update", "uninstall", "status"} {
		for _, output := range []string{"human", "json"} {
			t.Run(command+"-"+output, func(t *testing.T) {
				state := "installed"
				args := []string{command, "--no-color", "--output", output}
				if command != "status" {
					args = append(args, "--plan")
				}
				if command == "install" || command == "update" {
					args = append(args, "--version", "operator-v1.2.4")
				}
				if command == "install" {
					state = "absent"
				}
				run := runCLI(t, scenario{installation: state}, args...)
				run.wantExit(t, 0)
				run.assertReadOnly(t)
				run.assertPinnedContext(t, true)
				if output == "human" {
					if strings.TrimSpace(run.stdout) == "" || strings.ContainsRune(run.stdout+run.stderr, '\x1b') {
						t.Error("human output must be useful plain text")
					}
					if command == "status" && !strings.Contains(run.stdout, "1.2.3") {
						t.Error("human status does not show actual installed version")
					}
					return
				}
				result := run.result(t, command, modeFor(args))
				if result.Status != "success" {
					t.Errorf("status = %q, want success", result.Status)
				}
				if got := installationState(t, result.Data); got != state {
					t.Errorf("installation state = %q, want %q", got, state)
				}
				if state == "installed" {
					requireValue(t, result.Data["installedVersion"], "operator-v1.2.3", "installedVersion")
				}
				if command == "install" || command == "update" {
					requireValue(t, result.Data["targetVersion"], "operator-v1.2.4", "targetVersion")
				}
				if command != "status" && len(result.Changes) == 0 {
					t.Error("complete plan must describe intended changes")
				}
				if len(result.CompletedStages) != 0 || result.FailedStage != "" {
					t.Error("read-only success must not claim completed or failed mutation stages")
				}
			})
		}
	}
	for _, tc := range []struct {
		name, installation, ingress, state string
		ready                              bool
	}{
		{"absent-with-no-ingress", "absent", "none", "absent", false},
		{"absent-with-forbidden-ingress", "absent", "forbidden", "absent", false},
		{"installed-ready", "installed", "one", "installed", true},
		{"installed-not-ready", "not-ready", "one", "installed", false},
		{"partial-installation", "partial", "one", "partial", false},
		{"unowned-deployment", "conflict", "one", "conflict", false},
	} {
		t.Run("status-"+tc.name, func(t *testing.T) {
			run := runCLI(t, scenario{installation: tc.installation, ingress: tc.ingress}, "status", "--output", "json")
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			result := run.result(t, "status", "status")
			if got := installationState(t, result.Data); got != tc.state {
				t.Errorf("installation state = %q, want %q", got, tc.state)
			}
			if tc.state == "absent" || tc.ready {
				run.wantExit(t, 0)
				if result.Status != "success" {
					t.Errorf("truthful status should succeed: %q", result.Status)
				}
			} else {
				exit := 5
				if tc.state == "conflict" {
					exit = 4
				}
				run.wantExit(t, exit)
				if result.Status != "error" {
					t.Errorf("unhealthy installation status = %q, want error", result.Status)
				}
			}
			readiness, ok := result.Data["readiness"]
			if !ok {
				t.Fatal("status omits readiness")
			}
			if got := readinessIsReady(t, readiness); got != tc.ready {
				t.Errorf("readiness = %s, ready=%v, want %v", readiness, got, tc.ready)
			}
			if tc.installation == "installed" || tc.installation == "not-ready" {
				requireValue(t, result.Data["installedVersion"], "operator-v1.2.3", "actual installed version")
			}
			if tc.state == "absent" {
				if value := result.Data["installedVersion"]; len(value) > 0 && string(value) != `""` && string(value) != "null" {
					t.Errorf("absent status invented installed version: %s", value)
				}
			}
		})
	}
	for _, state := range []string{"partial", "conflict"} {
		t.Run("update-rejects-"+state, func(t *testing.T) {
			run := runCLI(t, scenario{installation: state}, "update", "--plan", "--version", "operator-v1.2.4", "--output", "json")
			run.wantExit(t, 4)
			run.assertReadOnly(t)
			run.assertPinnedContext(t, true)
			result := run.result(t, "update", "plan")
			if result.Status != "error" || installationState(t, result.Data) != state {
				t.Error("unsupported/ownership-conflicting update plan must explain actual installation state")
			}
		})
	}
	t.Run("explicit-application-removal-plan", func(t *testing.T) {
		run := runCLI(t, scenario{installation: "installed"}, "uninstall", "--plan", "--yes",
			"--remove-applications", "--application", "demo/one", "--application", "demo/two", "--output", "json")
		run.wantExit(t, 0)
		run.assertReadOnly(t)
		run.assertPinnedContext(t, true)
		result := run.result(t, "uninstall", "plan")
		for _, target := range []string{"demo/one", "demo/two"} {
			encoded, _ := json.Marshal(result.Changes)
			if !strings.Contains(string(encoded), target) {
				t.Errorf("intended changes omit explicitly selected destructive target %s", target)
			}
		}
	})
}

func modeFor(args []string) string {
	if args[0] == "status" {
		return "status"
	}
	if containsArg(args, "--plan") {
		return "plan"
	}
	return "execute"
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func containsInput(inputs []string, want string) bool {
	for _, input := range inputs {
		if strings.TrimPrefix(input, "--") == want {
			return true
		}
	}
	return false
}

func requireValue(t *testing.T, raw json.RawMessage, want, description string) {
	t.Helper()
	var value any
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil || !hasValue(value, want) {
		t.Errorf("%s = %s, want value %q", description, raw, want)
	}
}

// Configuration and readiness substructure is deliberately not prescribed by this slice.
func hasValue(value any, want string) bool {
	switch value := value.(type) {
	case string:
		return value == want
	case []any:
		for _, entry := range value {
			if hasValue(entry, want) {
				return true
			}
		}
	case map[string]any:
		for _, entry := range value {
			if hasValue(entry, want) {
				return true
			}
		}
	}
	return false
}

func installationState(t *testing.T, data map[string]json.RawMessage) string {
	t.Helper()
	for _, key := range []string{"installationState", "installation", "state"} {
		var state string
		if json.Unmarshal(data[key], &state) == nil && state != "" {
			return state
		}
		var nested struct{ State string }
		if json.Unmarshal(data[key], &nested) == nil && nested.State != "" {
			return nested.State
		}
	}
	t.Errorf("data lacks a recognizable installation state: %s", mustJSON(data))
	return ""
}

func readinessIsReady(t *testing.T, raw json.RawMessage) bool {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Errorf("invalid readiness: %s", raw)
		return false
	}
	if nested, ok := value.(map[string]any); ok {
		var found bool
		value, found = nested["ready"]
		if !found {
			value = nested["status"]
		}
	}
	switch value := value.(type) {
	case bool:
		return value
	case string:
		switch strings.ToLower(value) {
		case "ready", "true", "available":
			return true
		case "not-ready", "notready", "not ready", "unavailable", "absent", "unknown", "false", "partial", "conflict":
			return false
		}
	case nil:
		return false
	}
	t.Errorf("unrecognized readiness representation: %s", raw)
	return false
}

func mustJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("test fixture cannot encode JSON: %v", err))
	}
	return string(data)
}
