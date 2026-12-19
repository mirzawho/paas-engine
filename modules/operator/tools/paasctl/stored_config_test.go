package paasctl

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/validation"
)

// Named test-only installation variants reuse the existing Go fake client and
// ordinary scenario environment. No production flag or generic override API.
func storedClassFixture(state string) (string, bool) {
	switch state {
	case "stored-class-empty":
		return "", true
	case "stored-class-empty-segment":
		return "a..b", true
	case "stored-class-segment-leading-hyphen":
		return "a.-b", true
	case "stored-class-segment-trailing-hyphen":
		return "a-.b", true
	case "stored-class-leading-dot":
		return ".a", true
	case "stored-class-trailing-dot":
		return "a.", true
	case "stored-class-length-254":
		return strings.Repeat("a", 254), true
	case "stored-class-control-character":
		return "edge\nmain", true
	case "stored-class-valid":
		return "edge-main", true
	case "stored-class-single-component-253":
		return strings.Repeat("a", 253), true
	case "stored-class-long-components-253":
		return strings.Repeat("a", 125) + "." + strings.Repeat("b", 127), true
	default:
		return "", false
	}
}

// TestRejectMalformedStoredIngressClassNames describes: Reject malformed stored IngressClass names
//
// For otherwise coherent installed record and ready Deployment, stored configuration.ingressClass must follow same Kubernetes DNS1123 subdomain rules as explicit input. a..b, a.-b, a-.b, leading/trailing dot, empty and length254 are metadata conflict exit4/error/nonready, not installed success or update-selected-class usage error. Valid names including total253/single253 components remain supported without invented per-component63 limit. Status/update reads stay context-pinned/nonmutating; no raw invalid stored data in output. Preserve F1-F5 and PTY behavior.
func TestRejectMalformedStoredIngressClassNames(t *testing.T) {
	for _, tc := range []struct {
		state string
		valid bool
	}{
		{"stored-class-empty", false},
		{"stored-class-empty-segment", false},
		{"stored-class-segment-leading-hyphen", false},
		{"stored-class-segment-trailing-hyphen", false},
		{"stored-class-leading-dot", false},
		{"stored-class-trailing-dot", false},
		{"stored-class-length-254", false},
		{"stored-class-control-character", false},
		{"stored-class-valid", true},
		{"stored-class-single-component-253", true},
		{"stored-class-long-components-253", true},
	} {
		class, found := storedClassFixture(tc.state)
		if !found || (len(validation.IsDNS1123Subdomain(class)) == 0) != tc.valid {
			t.Fatal("stored-class fixture disagrees with existing Kubernetes DNS1123 subdomain validation")
		}
		for _, command := range []string{"status", "update"} {
			// Status does not require the configured class to be rediscovered.
			// Long valid boundaries exercise stored metadata, not fixture class
			// availability. Update's positive control is real fixture edge-main.
			if tc.valid && tc.state != "stored-class-valid" && command == "update" {
				continue
			}
			t.Run(tc.state+"/"+command, func(t *testing.T) {
				fixture := scenario{installation: tc.state, ingress: "one"}
				args, mode := []string{"status", "--output=json"}, "status"
				if command == "update" {
					args, mode = []string{"update", "--plan", "--version", "operator-v1.2.4", "--output=json"}, "plan"
				}
				run := runCLI(t, fixture, args...)
				// Do not echo malformed persisted input in failure diagnostics.
				wantExit := 4
				if tc.valid {
					wantExit = 0
				}
				if run.exit != wantExit {
					t.Errorf("stored-class %s exit=%d, want %d", command, run.exit, wantExit)
				}
				run.assertReadOnly(t)
				run.assertPinnedContext(t, true)
				result := run.result(t, command, mode)
				state, ready := installationState(t, result.Data), readinessIsReady(t, result.Data["readiness"])
				t.Logf("stored-class %s result: exit=%d status=%s installation=%s ready=%t",
					command, run.exit, result.Status, state, ready)
				if strings.TrimSpace(run.stderr) != "" {
					t.Error("stored configuration validation emitted unexpected stderr")
				}
				if len(result.CompletedStages) != 0 || result.FailedStage != "" {
					t.Error("stored configuration discovery claimed mutation execution stages")
				}
				var configuration map[string]any
				if err := json.Unmarshal(result.Data["configuration"], &configuration); err != nil {
					t.Fatal("configuration is not a JSON object")
				}
				if tc.valid {
					if result.Status != "success" || state != "installed" || !ready {
						t.Error("Kubernetes-valid stored class was not retained as a ready supported installation")
					}
					wantConfig := map[string]any{
						"ingressClass": class, "networkMode": "http", "traefikHttpEntrypoint": "web",
						"traefikHttpsEntrypoint": "websecure", "traefikCertificateResolver": "letsencrypt",
						"namespaces": []any{"demo"},
					}
					if !reflect.DeepEqual(configuration, wantConfig) {
						t.Error("valid stored configuration was rejected, reset or changed during inheritance")
					}
					requireValue(t, result.Data["installedVersion"], "operator-v1.2.3", "stored installed version")
					if command == "update" {
						requireValue(t, result.Data["targetVersion"], "operator-v1.2.4", "explicit update target")
						assertResourceQueried(t, run, "IngressClass")
					}
					return
				}
				if result.Status != "error" || state != "conflict" || ready {
					t.Error("malformed stored class must be an explained non-ready metadata conflict")
				}
				if _, retained := configuration["ingressClass"]; retained {
					t.Error("output retained an untrusted malformed stored class")
				}
				if class != "" {
					encoded, _ := json.Marshal(class)
					if strings.Contains(run.stdout+run.stderr, class) || strings.Contains(run.stdout+run.stderr, string(encoded)) {
						t.Error("output disclosed the malformed stored field value")
					}
				}
				for _, call := range run.calls {
					words := kubectlWords(call.Args)
					if call.Client != "kubectl" || len(words) < 2 || words[0] != "get" {
						continue
					}
					for _, resource := range strings.Split(words[1], ",") {
						if canonicalKind(strings.SplitN(resource, "/", 2)[0]) == "IngressClass" {
							t.Error("malformed stored configuration reached selected-class discovery instead of failing as metadata conflict")
						}
					}
				}
			})
		}
	}
	t.Run("fixture variants change only stored class on a ready installation", func(t *testing.T) {
		t.Setenv("PAASCTL_TEST_INSTALLATION", "installed")
		t.Setenv("PAASCTL_TEST_INGRESS", "one")
		baseline := fixtureObjects()
		for _, state := range []string{
			"stored-class-empty", "stored-class-empty-segment", "stored-class-segment-leading-hyphen",
			"stored-class-segment-trailing-hyphen", "stored-class-leading-dot", "stored-class-trailing-dot",
			"stored-class-length-254", "stored-class-control-character", "stored-class-valid",
			"stored-class-single-component-253", "stored-class-long-components-253",
		} {
			t.Setenv("PAASCTL_TEST_INSTALLATION", state)
			objects := fixtureObjects()
			changed := false
			for _, object := range objects {
				if object["kind"] != "ConfigMap" || object["metadata"].(map[string]any)["name"] != "paasctl-installation" {
					continue
				}
				data := object["data"].(map[string]any)
				var config map[string]any
				if err := json.Unmarshal([]byte(data["configuration"].(string)), &config); err != nil {
					t.Fatal("stored-class fixture has malformed configuration JSON")
				}
				want, _ := storedClassFixture(state)
				if config["ingressClass"] != want || data["ingressClass"] != want {
					t.Error("test-only stored-class override was not applied coherently")
				}
				// Normalize just the two representations of that field. All other
				// objects, metadata, versions and Deployment readiness must match.
				config["ingressClass"] = "edge-main"
				data["configuration"], data["ingressClass"] = mustJSON(config), "edge-main"
				changed = true
			}
			if !changed || !reflect.DeepEqual(objects, baseline) {
				t.Error("stored-class fixture changed more than the intended persisted field")
			}
		}
	})
}
