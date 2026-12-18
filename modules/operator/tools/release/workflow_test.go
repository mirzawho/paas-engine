package main

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"

	workflowyaml "go.yaml.in/yaml/v3"
)

func readTestWorkflow(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../../../../.github/workflows/" + name)
	if err != nil {
		t.Fatalf("required workflow %s is missing", name)
	}
	var workflow map[string]any
	if err := workflowyaml.Unmarshal(data, &workflow); err != nil {
		t.Fatalf("workflow %s is not valid YAML", name)
	}
	return workflow
}

func workflowSteps(job map[string]any) []map[string]any {
	var steps []map[string]any
	for _, raw := range asWorkflowList(job["steps"]) {
		steps = append(steps, objectMap(raw))
	}
	return steps
}

func asWorkflowList(value any) []any {
	if list, ok := value.([]any); ok {
		return list
	}
	if value == nil {
		return nil
	}
	return []any{value}
}

func workflowRunText(job map[string]any) string {
	var result []string
	for _, step := range workflowSteps(job) {
		if script, ok := step["run"].(string); ok {
			result = append(result, script)
		}
	}
	return strings.Join(result, "\n")
}

func workflowUses(value any, action string) bool {
	text, _ := value.(string)
	return strings.HasPrefix(text, action+"@")
}

// Evaluate the small GitHub expression vocabulary needed for branch/event
// guards. This tests the guard's truth table, not a particular substring/order.
// Unknown syntax is rejected rather than silently regarded as a safe guard.
type guardParser struct {
	tokens   []string
	position int
	values   map[string]string
}

var guardToken = regexp.MustCompile(`^\s*('(?:[^']*)'|"(?:[^"]*)"|==|!=|&&|\|\||[!()]|[a-zA-Z_][a-zA-Z0-9_.-]*)`)

func evalWorkflowGuard(expression string, values map[string]string) (bool, error) {
	expression = strings.TrimSpace(expression)
	expression = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(expression, "${{"), "}}"))
	parser := guardParser{values: values}
	for strings.TrimSpace(expression) != "" {
		match := guardToken.FindStringSubmatch(expression)
		if match == nil {
			return false, fmt.Errorf("unsupported guard syntax")
		}
		parser.tokens = append(parser.tokens, match[1])
		expression = expression[len(match[0]):]
	}
	result, err := parser.or()
	if err != nil || parser.position != len(parser.tokens) {
		return false, fmt.Errorf("invalid guard")
	}
	return result, nil
}

func (p *guardParser) take(token string) bool {
	if p.position < len(p.tokens) && p.tokens[p.position] == token {
		p.position++
		return true
	}
	return false
}
func (p *guardParser) or() (bool, error) {
	left, err := p.and()
	for p.take("||") {
		right, e := p.and()
		left = left || right
		if e != nil {
			err = e
		}
	}
	return left, err
}
func (p *guardParser) and() (bool, error) {
	left, err := p.atom()
	for p.take("&&") {
		right, e := p.atom()
		left = left && right
		if e != nil {
			err = e
		}
	}
	return left, err
}
func (p *guardParser) atom() (bool, error) {
	if p.take("!") {
		value, err := p.atom()
		return !value, err
	}
	if p.take("(") {
		value, err := p.or()
		if !p.take(")") {
			return false, fmt.Errorf("unclosed guard")
		}
		return value, err
	}
	left, err := p.value()
	if err != nil {
		return false, err
	}
	if p.take("==") {
		right, e := p.value()
		return left == right, e
	}
	if p.take("!=") {
		right, e := p.value()
		return left != right, e
	}
	if left == "true" || left == "false" {
		return left == "true", nil
	}
	return false, fmt.Errorf("nonboolean guard")
}
func (p *guardParser) value() (string, error) {
	if p.position == len(p.tokens) {
		return "", fmt.Errorf("missing guard value")
	}
	token := p.tokens[p.position]
	p.position++
	if strings.HasPrefix(token, "'") || strings.HasPrefix(token, `"`) {
		return token[1 : len(token)-1], nil
	}
	if token == "true" || token == "false" {
		return token, nil
	}
	if token == "success" || token == "always" || token == "cancelled" || token == "failure" {
		if !p.take("(") || !p.take(")") {
			return "", fmt.Errorf("invalid status function")
		}
		if token == "always" {
			return "true", nil
		}
		return p.values[token], nil
	}
	if value, ok := p.values[token]; ok {
		return value, nil
	}
	return "", fmt.Errorf("unsupported guard variable")
}

func requireManualMainGuard(t *testing.T, job map[string]any) {
	t.Helper()
	expression, _ := job["if"].(string)
	if expression == "" {
		t.Error("job has no explicit manual-main guard")
		return
	}
	for _, event := range []string{"workflow_dispatch", "push", "pull_request"} {
		for _, ref := range []string{"refs/heads/main", "refs/heads/feature", "refs/tags/main"} {
			refName := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")
			refType := "branch"
			if strings.HasPrefix(ref, "refs/tags/") {
				refType = "tag"
			}
			values := map[string]string{
				"github.event_name": event, "github.ref": ref, "github.ref_name": refName,
				"github.ref_type": refType,
				"success":         "true", "failure": "false", "cancelled": "false",
			}
			for _, token := range regexp.MustCompile(`needs\.[a-zA-Z0-9_-]+\.result`).FindAllString(expression, -1) {
				values[token] = "success"
			}
			got, err := evalWorkflowGuard(expression, values)
			want := event == "workflow_dispatch" && ref == "refs/heads/main"
			if err != nil || got != want {
				t.Errorf("guard truth table incorrect for %s %s (want %v)", event, ref, want)
			}
		}
	}
}

func requireSuccessfulValidation(t *testing.T, job map[string]any, validationID string) {
	t.Helper()
	expression, _ := job["if"].(string)
	// GitHub adds success() implicitly unless an explicit status function is
	// present. A safe explicit always() + needs.result check is also permitted.
	hasStatus := regexp.MustCompile(`\b(success|always|failure|cancelled)\s*\(`).MatchString(expression)
	for _, outcome := range []string{"failure", "cancelled", "skipped"} {
		values := map[string]string{
			"github.event_name": "workflow_dispatch", "github.ref": "refs/heads/main",
			"github.ref_name": "main", "github.ref_type": "branch",
			"needs." + validationID + ".result": outcome, "success": "false",
			"failure": fmt.Sprint(outcome == "failure"), "cancelled": fmt.Sprint(outcome == "cancelled"),
		}
		got, err := evalWorkflowGuard(expression, values)
		if !hasStatus {
			got = false
		}
		if err != nil || got {
			t.Errorf("publication bypasses validation outcome %s, or has an unsupported guard", outcome)
		}
	}
}

func TestWorkflowGuardAssertionTruthTable(t *testing.T) {
	for _, expression := range []string{
		"${{ github.event_name == 'workflow_dispatch' && github.ref == 'refs/heads/main' }}",
		"github.ref == 'refs/heads/main' && (github.event_name == 'workflow_dispatch')",
		"always() && needs.validation.result == 'success' && github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'",
		"github.ref_type == 'branch' && github.ref_name == 'main' && github.event_name == 'workflow_dispatch'",
	} {
		requireManualMainGuard(t, map[string]any{"if": expression})
		requireSuccessfulValidation(t, map[string]any{"if": expression}, "validation")
	}
	if got, err := evalWorkflowGuard("true || false && false", nil); err != nil || !got {
		t.Fatal("guard parser precedence is broken")
	}
	if _, err := evalWorkflowGuard("unknown.variable == 'main'", nil); err == nil {
		t.Fatal("guard parser silently accepts unsupported syntax")
	}
	t.Run("workflow flags and package path", func(t *testing.T) {
		flags := workflowFlags(`go run ./tools/release --mode prepare --package-dir "$PACKAGE_DIR" --version "${{ inputs.version }}" --source-revision="${{ github.sha }}"`)
		if flags["mode"] != "prepare" || flags["version"] != "${{ inputs.version }}" || flags["source-revision"] != "${{ github.sha }}" {
			t.Fatal("workflow flag assertion parser is broken")
		}
		workflow := map[string]any{
			"defaults": map[string]any{"run": map[string]any{"working-directory": "modules/operator"}},
			"env":      map[string]any{"PACKAGE_DIR": "bin/unused"},
		}
		job := map[string]any{"env": map[string]any{"PACKAGE_DIR": "bin/release"}}
		if got := workflowPackagePath(flags["package-dir"], workflow, job, nil, true); got != "modules/operator/bin/release" {
			t.Fatal("workflow package path/env assertion is broken")
		}
	})
}

var originalRequiredSuites = []string{
	"TestValidateApplicationInputBeforeStorage", "TestRejectInvalidAPIRequestsThroughAdmission",
	"TestPrepareAdmissionTLSAndExplicitNamespacesSafely", "TestPrepareTargetNamespacesWithoutAdoption",
	"TestBootstrapNamespacesThroughTheKubernetesAPI", "TestRequireTheApplicationControllerOwnerAndUID",
	"TestReconcileTheDesiredDeploymentWithoutNetworking", "TestReconcileEnvironmentSourcesAndIsolatedOverwrite",
	"TestConvergeOptionalServiceAndIngressResources", "TestReportReadinessOnlyForTheLatestConvergedSpec",
	"TestRequireACurrentExecutionPodBeforeReportingReady", "TestAttributePodFailuresToTheCurrentUIDChainAndExecution",
	"TestConvertValuesWithoutPrecisionLoss", "TestSelectExactSecretRepresentations",
	"TestSelectLastWinningGroupItemDeterministically", "TestParseExplicitInstallationScope",
	"TestRunAScopedManagerWithAdmissionAndDeploymentReconciliation", "TestRecoverManagedResourcesThroughAPIEventsAndRestart",
	"TestRenderConfigurableCoordinatedInstallManifests", "TestRejectInvalidPackageSettings",
	"TestFailTheRequiredTestGateWhenAnyNamedSuiteIsAbsent", "TestDeliveredHTTPSampleFixturesMatchTheIssueContract",
	"TestConvergeNetworkLifecycleThroughKubernetesAPI", "TestReportLatestExecutionStatusThroughKubernetesAPI",
	"TestPreserveExactStringsThroughFinalApplicationAPI",
}

var releaseRequiredSuites = []string{
	"TestPrepareCoordinatedReleaseAssets", "TestRejectIncompleteOrMismatchedRelease",
	"TestVerifyDownloadedReleaseChecksums", "TestPublishOnlyCompleteNewVersion",
	"TestReleaseWorkflowRequiresManualValidatedMain",
}

var clusterScopeRequiredSuites = []string{
	"TestRenderExplicitClusterWidePermissionsAndCoordinatedWorkloads",
	"TestPackageScopeCLIRejectsMissingOrMixedSelection",
	"TestBootstrapAllNamespaceInstallationWithoutPreparingUserNamespaces",
	"TestValidateClusterWideCoordinatedReleaseAssetsWithoutAFixedNamespaceList",
	"TestRejectInconsistentOrExcessClusterWideReleasePermissions",
}

var releaseModeFlag = regexp.MustCompile(`--mode(?:=|\s+)["']?(prepare|verify|publish)\b`)
var workflowFlag = regexp.MustCompile(`--([a-z-]+)(?:=|\s+)["']?(\$\{\{[^}]+\}\}|[^\s\\]+)`)

func workflowFlags(command string) map[string]string {
	result := map[string]string{}
	for _, match := range workflowFlag.FindAllStringSubmatch(command, -1) {
		result[match[1]] = strings.Trim(match[2], `"'`)
	}
	return result
}

func resolveWorkflowValue(value string, workflow, job, step map[string]any) string {
	env := map[string]string{}
	for _, context := range []map[string]any{workflow, job, step} {
		for key, raw := range objectMap(context["env"]) {
			env[key] = fmt.Sprint(raw)
		}
	}
	for range len(env) + 1 {
		for key, replacement := range env {
			value = strings.ReplaceAll(value, "${{ env."+key+" }}", replacement)
			value = strings.ReplaceAll(value, "${{env."+key+"}}", replacement)
			value = strings.ReplaceAll(value, "${"+key+"}", replacement)
			value = regexp.MustCompile(`\$`+regexp.QuoteMeta(key)+`\b`).ReplaceAllStringFunc(value, func(string) string { return replacement })
		}
	}
	return strings.ReplaceAll(value, " ", "")
}

func workflowPackagePath(value string, workflow, job, step map[string]any, run bool) string {
	value = resolveWorkflowValue(value, workflow, job, step)
	workspaceAbsolute := strings.HasPrefix(value, "${{github.workspace}}/")
	value = strings.TrimPrefix(value, "${{github.workspace}}/")
	workingDirectory := ""
	if run && !workspaceAbsolute {
		for _, context := range []map[string]any{workflow, job} {
			if configured, ok := objectMap(objectMap(context["defaults"])["run"])["working-directory"].(string); ok {
				workingDirectory = configured
			}
		}
		if configured, ok := step["working-directory"].(string); ok {
			workingDirectory = configured
		}
		workingDirectory = resolveWorkflowValue(workingDirectory, workflow, job, step)
		workingDirectory = strings.TrimPrefix(workingDirectory, "${{github.workspace}}/")
	}
	return path.Clean(path.Join(workingDirectory, value))
}

func TestReleaseWorkflowRequiresManualValidatedMain(t *testing.T) {
	t.Run("existing pipeline remains reusable and validated", func(t *testing.T) {
		workflow := readTestWorkflow(t, "operator.yml")
		events := objectMap(workflow["on"])
		for _, event := range []string{"pull_request", "push", "workflow_dispatch", "workflow_call"} {
			if _, exists := events[event]; !exists {
				t.Errorf("existing pipeline missing %s trigger", event)
			}
		}
		if objectMap(workflow["permissions"])["contents"] != "read" {
			t.Error("validation pipeline must retain contents read baseline")
		}
		jobs := objectMap(workflow["jobs"])
		foundPackage := false
		var scripts string
		for _, raw := range jobs {
			job := objectMap(raw)
			scripts += workflowRunText(job) + "\n"
			if job["permissions"] == "write-all" || objectMap(job["permissions"])["contents"] == "write" {
				t.Error("existing validation pipeline acquired publication authority")
			}
			if job["continue-on-error"] == true {
				t.Error("validation job can ignore required failures")
			}
			for _, step := range workflowSteps(job) {
				if step["continue-on-error"] == true {
					t.Error("validation step can ignore required failures")
				}
				if workflowUses(step["uses"], "actions/upload-artifact") {
					with := objectMap(step["with"])
					if with["name"] != "operator-${{ github.sha }}-linux-arm64" {
						continue
					}
					foundPackage = true
					if with["if-no-files-found"] != "error" {
						t.Error("coordinated artifact upload permits missing files")
					}
					for _, asset := range testAssets {
						if !strings.Contains(fmt.Sprint(with["path"]), "modules/operator/bin/package/"+asset) {
							t.Errorf("coordinated artifact omits %s", asset)
						}
					}
				}
				if strings.Contains(fmt.Sprint(step["run"]), "make package") {
					env := objectMap(step["env"])
					for key, want := range map[string]string{"SOURCE_REVISION": "${{ github.sha }}", "PLATFORM": "linux/arm64", "INGRESS_CLASS": "traefik"} {
						if env[key] != want {
							t.Errorf("validated package %s differs from supported release", key)
						}
					}
					if value := env["TARGET_NAMESPACES"]; value != nil && value != "" {
						t.Error("standard validated package overrides cluster-wide defaults with a restricted namespace list")
					}
				}
			}
		}
		if !foundPackage {
			t.Error("existing pipeline no longer uploads the same-source coordinated artifact")
		}
		for _, command := range []string{"make vet", "make generate manifests", "git diff --exit-code", "make package", "./tools/requiredtests"} {
			if !strings.Contains(scripts, command) {
				t.Errorf("existing validation removed %s", command)
			}
		}
		words := map[string]bool{}
		for _, word := range strings.Fields(strings.ReplaceAll(scripts, "\\\n", " ")) {
			words[word] = true
		}
		required := append(append([]string{}, originalRequiredSuites...), releaseRequiredSuites...)
		for _, suite := range append(required, clusterScopeRequiredSuites...) {
			if !words[suite] {
				t.Errorf("required-suite gate omits %s", suite)
			}
		}
	})
	t.Run("manual main same-run validated publication", func(t *testing.T) {
		workflow := readTestWorkflow(t, "operator-release.yml")
		events := objectMap(workflow["on"])
		if len(events) != 1 {
			t.Error("release workflow must expose only workflow_dispatch")
		}
		dispatch, exists := events["workflow_dispatch"]
		if !exists {
			t.Fatal("release workflow has no deliberate manual trigger")
		}
		input := objectMap(objectMap(objectMap(dispatch)["inputs"])["version"])
		if input["required"] != true {
			t.Error("release version input is not required")
		}
		if _, exists := input["default"]; exists {
			t.Error("release version input has a fabricated default")
		}
		if objectMap(workflow["permissions"])["contents"] != "read" {
			t.Error("workflow baseline is not contents read")
		}
		jobs := objectMap(workflow["jobs"])
		var validateID, publishID string
		var validate, publish map[string]any
		for id, raw := range jobs {
			job := objectMap(raw)
			if job["uses"] == "./.github/workflows/operator.yml" {
				validateID, validate = id, job
			}
			hasPublish := false
			for _, step := range workflowSteps(job) {
				for _, match := range releaseModeFlag.FindAllStringSubmatch(fmt.Sprint(step["run"]), -1) {
					hasPublish = hasPublish || match[1] == "publish"
				}
			}
			if hasPublish {
				if publishID != "" {
					t.Error("more than one publication job")
				}
				publishID, publish = id, job
			}
		}
		if validateID == "" {
			t.Fatal("release does not call the existing validation/package workflow")
		}
		if publishID == "" {
			t.Fatal("release has no package publication job")
		}
		requireManualMainGuard(t, validate)
		requireManualMainGuard(t, publish)
		depends := false
		for _, dependency := range asWorkflowList(publish["needs"]) {
			depends = depends || dependency == validateID
		}
		if !depends {
			t.Error("publication does not depend on successful called validation")
		}
		requireSuccessfulValidation(t, publish, validateID)
		for id, raw := range jobs {
			permissions := objectMap(objectMap(raw)["permissions"])
			if id == publishID {
				if permissions["contents"] != "write" {
					t.Error("publication job lacks explicitly scoped contents write")
				}
			} else if objectMap(raw)["permissions"] == "write-all" || permissions["contents"] == "write" {
				t.Error("nonpublication job has contents write")
			}
		}
		downloadIndex := -1
		downloadPath := ""
		var modes []string
		var packageDir string
		for index, step := range workflowSteps(publish) {
			if workflowUses(step["uses"], "actions/checkout") {
				if ref, explicit := objectMap(step["with"])["ref"]; explicit && ref != "${{ github.sha }}" {
					t.Error("publisher checks out a different source revision")
				}
			}
			if workflowUses(step["uses"], "actions/download-artifact") {
				if downloadIndex != -1 {
					t.Error("publisher downloads multiple artifacts")
				}
				downloadIndex = index
				with := objectMap(step["with"])
				downloadPath = workflowPackagePath(fmt.Sprint(with["path"]), workflow, publish, step, false)
				if with["path"] == nil {
					downloadPath = "."
				}
				if with["name"] != "operator-${{ github.sha }}-linux-arm64" {
					t.Error("publisher does not select the exact validated source artifact")
				}
				if runID, explicit := with["run-id"]; explicit && runID != "${{ github.run_id }}" {
					t.Error("publisher downloads another workflow run")
				}
				if pattern, exists := with["pattern"]; exists && pattern != "" {
					t.Error("wildcard release artifacts are not a coordinated package")
				}
			}
			script, _ := step["run"].(string)
			if strings.Contains(script, "make package") || strings.Contains(script, "docker build") {
				t.Error("publisher rebuilds rather than publishing validated artifact bytes")
			}
			// Process commands separately; mode ordering may span steps or share
			// a fail-fast shell block. Job/step identifiers are intentionally free.
			normalized := strings.ReplaceAll(script, "\\\n", " ")
			for _, command := range regexp.MustCompile(`\n|&&|;`).Split(normalized, -1) {
				match := releaseModeFlag.FindStringSubmatch(command)
				if match == nil {
					continue
				}
				if downloadIndex == -1 || index <= downloadIndex {
					t.Error("release command precedes coordinated artifact download")
				}
				modes = append(modes, match[1])
				flags := workflowFlags(command)
				version := resolveWorkflowValue(flags["version"], workflow, publish, step)
				source := resolveWorkflowValue(flags["source-revision"], workflow, publish, step)
				dir := resolveWorkflowValue(flags["package-dir"], workflow, publish, step)
				if version != "${{inputs.version}}" && version != "${{github.event.inputs.version}}" {
					t.Error("release command does not use the explicit version input")
				}
				if source != "${{github.sha}}" {
					t.Error("release command is not pinned to the validated source")
				}
				if dir == "" {
					t.Error("release command lacks explicit package directory")
				}
				if workflowPackagePath(flags["package-dir"], workflow, publish, step, true) != downloadPath {
					t.Error("release command does not consume the downloaded artifact directory")
				}
				if packageDir == "" {
					packageDir = dir
				} else if packageDir != dir {
					t.Error("release stages use different packages")
				}
			}
		}
		if downloadIndex == -1 {
			t.Error("publisher does not download the same-run package")
		}
		if strings.Join(modes, ",") != "prepare,verify,publish" {
			t.Error("publisher must prepare, verify, then publish exactly once")
		}
	})
}

func TestWorkflowGuardRejectsOrdinaryEvents(t *testing.T) {
	for _, event := range []string{"push", "pull_request"} {
		result, err := evalWorkflowGuard("github.event_name == 'workflow_dispatch' && github.ref == 'refs/heads/main'", map[string]string{"github.event_name": event, "github.ref": "refs/heads/main"})
		if err != nil || result {
			t.Fatal("guard assertion accepts ordinary publication")
		}
	}
}
