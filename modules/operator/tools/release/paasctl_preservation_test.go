package main

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestPaasctlStaticLogoOnlyDecoratesHumanTerminal(t *testing.T) {
	const logo = "░▒▓███████▓▒░"
	for _, terminal := range []bool{false, true} {
		for _, output := range []string{"human", "json"} {
			run := paasctlRun(t, "", "", terminal, "status", "--output", output)
			count := strings.Count(run.stdout, logo)
			if terminal && output == "human" {
				if count == 0 {
					t.Error("human terminal omitted original static logo")
				}
				if strings.ContainsAny(run.stdout, "\x1b\b") {
					t.Error("static terminal logo/output must not use redraw controls")
				}
			} else if count != 0 {
				t.Error("redirected or machine output contains terminal logo")
			}
			if output == "json" {
				var result paasctlResult
				if json.Unmarshal([]byte(strings.TrimSpace(run.stdout)), &result) != nil || result.Status != "success" {
					t.Error("JSON result decorated or invalid")
				}
			}
			if run.exit != 0 {
				t.Errorf("status failed: exit=%d", run.exit)
			}
			paasctlNoChanges(t, run)
		}
	}
}

func TestPaasctlHumanInstallPromptsSequentiallyAndDeclineChangesNothing(t *testing.T) {
	const network = `(?im)^[^\n{}]*network[^\n{}]*[:?>][ \t]*$`
	const http = `(?im)^[^\n{}]*HTTP entrypoint[^\n{}]*[:?>][ \t]*$`
	const https = `(?im)^[^\n{}]*HTTPS entrypoint[^\n{}]*[:?>][ \t]*$`
	const resolver = `(?im)^[^\n{}]*(?:certificate )?resolver[^\n{}]*[:?>][ \t]*$`
	const confirm = `(?im)^[^\n{}]*(?:proceed|confirm|continue)[^\n{}]*[:?>][ \t]*$`
	for _, tc := range []struct {
		name  string
		steps []paasctlQuestion
		want  []string
	}{
		{"HTTP default", []paasctlQuestion{{network, "\n"}, {confirm, "n\n"}}, []string{`"networkMode":"http"`, `"traefikHttpEntrypoint":"web"`, `"traefikHttpsEntrypoint":"websecure"`, `"traefikCertificateResolver":"letsencrypt"`}},
		{"HTTPS omitted settings use sequential defaults", []paasctlQuestion{{network, "2\n"}, {http, "\n"}, {https, "\n"}, {resolver, "\n"}, {confirm, "n\n"}}, []string{`"networkMode":"traefik-https"`, `"traefikHttpEntrypoint":"web"`, `"traefikHttpsEntrypoint":"websecure"`, `"traefikCertificateResolver":"letsencrypt"`}},
		{"HTTPS explicit answers", []paasctlQuestion{{network, "2\n"}, {http, "fixture-http\n"}, {https, "fixture-https\n"}, {resolver, "fixture-resolver\n"}, {confirm, "n\n"}}, []string{`"networkMode":"traefik-https"`, `"traefikHttpEntrypoint":"fixture-http"`, `"traefikHttpsEntrypoint":"fixture-https"`, `"traefikCertificateResolver":"fixture-resolver"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := paasctlRunConversation(t, "", "", true, nil, tc.steps, "install", "--version", testVersion)
			if run.steps != len(tc.steps) || run.timedOut {
				t.Errorf("answered %d/%d sequential questions timedOut=%t", run.steps, len(tc.steps), run.timedOut)
			}
			if run.exit != 0 || !regexp.MustCompile(`(?i)cancel|declin|no changes`).MatchString(run.stdout) {
				t.Errorf("decline must finish without execution: exit=%d", run.exit)
			}
			if len(run.chunks) > 0 && regexp.MustCompile(`(?i)HTTP entrypoint[^\n]*[:?>]`).MatchString(run.chunks[0]) {
				t.Error("later question appeared before network was selected")
			}
			for _, want := range tc.want {
				if !strings.Contains(run.stdout, want) {
					t.Errorf("confirmation omitted selected/default setting %s", want)
				}
			}
			for _, call := range run.calls {
				if call.Mutation || call.Client != "kubectl" {
					t.Error("declined install mutated or downloaded")
				}
			}
		})
	}
}

func TestPaasctlMissingRecordedRuntimeResourceCannotReportReady(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	installed := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if installed.exit != 0 {
		t.Fatalf("installed fixture prerequisite failed: %q", installed.result.Message)
	}
	var objects []map[string]any
	removed := false
	for _, object := range installed.state {
		if object["kind"] == "Service" && nested(object, "metadata", "name") == "operator-webhook" {
			removed = true
			continue
		}
		objects = append(objects, object)
	}
	if !removed {
		t.Fatal("fixture lacks recorded runtime Service")
	}
	run := paasctlRunWithState(t, dir, "", false, objects, "status", "--output", "json")
	if run.exit != 5 || run.result.Status == "success" || stringValue(run.result.Data["installationState"]) != "partial" || nested(run.result.Data, "readiness", "ready") != false {
		t.Errorf("missing recorded runtime resource reported healthy: exit=%d data=%v", run.exit, run.result.Data)
	}
	paasctlNoChanges(t, run)
}

func TestPaasctlMalformedStoredConfigurationIsMetadataConflict(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	installed := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if installed.exit != 0 {
		t.Fatalf("installed fixture prerequisite failed: %q", installed.result.Message)
	}
	for _, defect := range []string{"invalid ingress", "invalid mode", "wrong setting type", "missing resolver"} {
		t.Run(defect, func(t *testing.T) {
			objects := paasctlCloneObjects(t, installed.state)
			changed := false
			for _, object := range objects {
				if object["kind"] == "ConfigMap" && nested(object, "metadata", "name") == "paasctl-installation" {
					data := mapping(object["data"])
					var receipt map[string]any
					if json.Unmarshal([]byte(stringValue(data["state"])), &receipt) != nil {
						t.Fatal("invalid fixture receipt")
					}
					config := mapping(receipt["configuration"])
					switch defect {
					case "invalid ingress":
						config["ingressClass"] = "Invalid/Ingress"
					case "invalid mode":
						config["networkMode"] = "unsupported-mode"
					case "wrong setting type":
						config["traefikHttpEntrypoint"] = true
					case "missing resolver":
						delete(config, "traefikCertificateResolver")
					}
					data["state"] = string(testJSON(t, receipt))
					changed = true
				}
			}
			if !changed {
				t.Fatal("fixture receipt not mutated")
			}
			for _, args := range [][]string{{"status", "--output", "json"}, {"update", "--plan", "--version", testVersion, "--output", "json"}} {
				run := paasctlRunWithState(t, dir, "", false, objects, args...)
				if run.exit != 4 || run.result.Status != "error" || stringValue(run.result.Data["installationState"]) != "conflict" || !regexp.MustCompile(`(?i)metadata|conflict`).MatchString(run.result.Message) {
					t.Errorf("malformed stored config must fail as metadata conflict before usage/config processing: exit=%d status=%s message=%q", run.exit, run.result.Status, run.result.Message)
				}
				paasctlNoChanges(t, run)
				if !reflect.DeepEqual(run.state, objects) {
					t.Error("malformed metadata inspection altered API state")
				}
			}
		})
	}
}

func TestPaasctlHumanUninstallDeclineSucceedsWithoutChanges(t *testing.T) {
	dir := paasctlBuilderPackage(t)
	installed := paasctlRun(t, dir, "", false, "install", "--yes", "--version", testVersion, "--output", "json")
	if installed.exit != 0 {
		t.Fatalf("installed fixture prerequisite failed: %q", installed.result.Message)
	}
	questions := []paasctlQuestion{{Expect: `(?im)^[^\n{}]*(?:proceed|confirm|continue)[^\n{}]*[:?>][ \t]*$`, Send: "n\n"}}
	run := paasctlRunConversation(t, dir, "", true, installed.state, questions, "uninstall")
	if run.steps != len(questions) || run.timedOut {
		t.Errorf("uninstall confirmation not answered: answered=%d/%d timedOut=%t", run.steps, len(questions), run.timedOut)
	}
	if !regexp.MustCompile(`(?i)cancel|declin|no changes`).MatchString(run.stdout) {
		t.Error("declined uninstall did not report cancellation")
	}
	if run.exit != 0 {
		t.Errorf("declined uninstall exit=%d, want successful cancellation exit 0", run.exit)
	}
	paasctlNoChanges(t, run)
	if !reflect.DeepEqual(run.state, installed.state) {
		t.Error("declined uninstall changed installed API state")
	}
	t.Logf("declined uninstall: exit=%d answered=%d timedOut=%t; calls=%d; API state unchanged=%t", run.exit, run.steps, run.timedOut, len(run.calls), reflect.DeepEqual(run.state, installed.state))
}
