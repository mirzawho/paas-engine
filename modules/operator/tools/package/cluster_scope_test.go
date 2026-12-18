package main

import (
	"bytes"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

// Run the real CLI in a subprocess so flag errors, stdout and stdin are covered
// without changing process-global descriptors in the parent test.
func TestPackageScopeCLIProcess(t *testing.T) {
	if os.Getenv("PAAS_TEST_PACKAGE_SCOPE_CLI") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"package"}, os.Args[i+1:]...)
			if err := run(); err != nil {
				os.Stderr.WriteString(err.Error() + "\n")
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(2)
}

func scopeCLI(t *testing.T, input []byte, scope ...string) ([]byte, []byte, error) {
	t.Helper()
	args := append([]string{"-test.run=^TestPackageScopeCLIProcess$", "--", "--image=operator:scope-test", "--ingress-class=scope-class"}, scope...)
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "PAAS_TEST_PACKAGE_SCOPE_CLI=1")
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	return output, stderr.Bytes(), err
}

func scopeProductInput(t *testing.T) []byte {
	t.Helper()
	cmd := exec.Command("../../bin/kustomize-v5.8.3", "build", "../../config/default")
	output, err := cmd.Output()
	if err != nil {
		t.Fatal("checked-in product manifests could not be built with the existing pinned kustomize")
	}
	return output
}

func selectAllNamespaces(t *testing.T, settings *Settings) {
	t.Helper()
	field := reflect.ValueOf(settings).Elem().FieldByName("AllNamespaces")
	if !field.IsValid() || field.Kind() != reflect.Bool || !field.CanSet() {
		t.Fatal("missing minimal Settings.AllNamespaces bool interface; CLI tests independently measure behavior")
	}
	field.SetBool(true)
}

func scopeExactRuntimeRules(t *testing.T, object map[string]any) {
	t.Helper()
	data, err := yaml.Marshal(object)
	if err != nil {
		t.Fatal("could not encode runtime permission object")
	}
	var role rbacv1.ClusterRole
	if err := yaml.Unmarshal(data, &role); err != nil {
		t.Fatal("could not decode runtime permission rules")
	}
	want := map[string]bool{}
	for key, verbs := range map[string]string{
		"/configmaps": "create delete get list patch watch", "/secrets": "create delete get list patch watch", "/services": "create delete get list patch watch",
		"/pods": "get list watch", "apps/deployments": "create get list patch watch", "apps/replicasets": "get list watch",
		"networking.k8s.io/ingresses": "create delete get list patch watch", "paas.mhmirzaei.ir/applications": "get list watch", "paas.mhmirzaei.ir/applications/status": "get patch update",
	} {
		for _, verb := range strings.Fields(verbs) {
			want[key+"/"+verb] = true
		}
	}
	got := map[string]bool{}
	if role.AggregationRule != nil {
		t.Error("runtime permissions must not aggregate additional roles")
	}
	for _, rule := range role.Rules {
		if len(rule.NonResourceURLs) != 0 || len(rule.ResourceNames) != 0 {
			t.Error("runtime role has unexpected non-resource or name-restricted access")
		}
		for _, group := range rule.APIGroups {
			for _, resource := range rule.Resources {
				for _, verb := range rule.Verbs {
					got[group+"/"+resource+"/"+verb] = true
				}
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("runtime permissions differ from exact controller operations: got %v, want %v", got, want)
	}
}

func scopeAssertClusterPackage(t *testing.T, output []byte) {
	t.Helper()
	roles, bindings, workloads := 0, 0, 0
	for _, object := range decodePackage(t, output) {
		kind, _ := object["kind"].(string)
		meta := packageMap(object["metadata"])
		stage := packageMap(meta["labels"])[stageLabel]
		switch kind {
		case "Namespace", "Secret":
			t.Errorf("cluster package must not emit %s", kind)
		case "Role", "RoleBinding", "ClusterRole", "ClusterRoleBinding":
			if stage == "runtime" {
				if kind == "Role" || kind == "RoleBinding" {
					t.Error("cluster-wide runtime still requires per-namespace permissions")
					continue
				}
				if meta["name"] != "operator" || (meta["namespace"] != nil && meta["namespace"] != "") {
					t.Error("runtime cluster permissions have unexpected identity or namespace")
				}
				if kind == "ClusterRole" {
					roles++
					scopeExactRuntimeRules(t, object)
				} else {
					bindings++
					if !reflect.DeepEqual(object["subjects"], []any{map[string]any{"kind": "ServiceAccount", "name": "operator", "namespace": "paas-system"}}) ||
						!reflect.DeepEqual(object["roleRef"], map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "operator"}) {
						t.Error("runtime binding grants another identity, user, or role")
					}
				}
			} else {
				if stage != "bootstrap" || meta["name"] != "operator-bootstrap" {
					t.Error("unexpected permission object outside the separate bootstrap identity")
				}
				if strings.HasSuffix(kind, "Binding") {
					if !reflect.DeepEqual(object["subjects"], []any{map[string]any{"kind": "ServiceAccount", "name": "operator-bootstrap", "namespace": "paas-system"}}) ||
						packageMap(object["roleRef"])["name"] != "operator-bootstrap" {
						t.Error("bootstrap permissions grant runtime or user access")
					}
				}
			}
		case "Job", "Deployment":
			workloads++
			pod := packageMap(packageMap(packageMap(object["spec"])["template"])["spec"])
			containers, _ := pod["containers"].([]any)
			if len(containers) != 1 {
				t.Fatal("packaged workload must have exactly one Operator container")
			}
			container := packageMap(containers[0])
			args, _ := container["args"].([]any)
			all, bootstrap := 0, 0
			for _, raw := range args {
				arg, _ := raw.(string)
				if arg == "--all-namespaces" || arg == "--all-namespaces=true" {
					all++
				}
				if arg == "--bootstrap-only" || arg == "--bootstrap-only=true" {
					bootstrap++
				}
				if arg == "--namespaces" || strings.HasPrefix(arg, "--namespaces=") {
					t.Error("cluster workload still supplies a restricted scope")
				}
			}
			if all != 1 || packageFlag(args, "--ingress-class") != "scope-class" || container["image"] != "operator:scope-test" || container["imagePullPolicy"] != "Never" {
				t.Error("runtime and bootstrap do not share explicit all-namespace scope, image, and ingress class")
			}
			account := "operator"
			if kind == "Job" {
				account = "operator-bootstrap"
				if bootstrap != 1 || stage != "bootstrap" {
					t.Error("bootstrap Job does not select bootstrap-only execution")
				}
			} else if bootstrap != 0 || stage != "runtime" {
				t.Error("runtime Deployment selects bootstrap-only execution or the wrong installation stage")
			}
			if pod["serviceAccountName"] != account || meta["namespace"] != "paas-system" {
				t.Error("bootstrap/runtime workload identity separation changed")
			}
		}
	}
	if roles != 1 || bindings != 1 || workloads != 2 {
		t.Errorf("cluster package counts: runtime ClusterRoles=%d ClusterRoleBindings=%d workloads=%d; want 1,1,2", roles, bindings, workloads)
	}
}

// TestRenderExplicitClusterWidePermissionsAndCoordinatedWorkloads describes: Render explicit cluster wide permissions and coordinated workloads
//
// Issue #34 AC-1 AC-8 AC-9: Settings explicitly selects all namespaces and emits one runtime ClusterRole and ClusterRoleBinding for paas-system/operator with exactly existing controller-required types verbs and status subresource, no wildcard cluster-admin namespace permissions or user bindings; no per-user-namespace Roles or Namespace objects. Both bootstrap Job and runtime Deployment select --all-namespaces with no restricted arguments, image and ingress class remain coordinated. Explicit restricted settings still emit bounded per-namespace Roles and reject mixed or empty scope. Inspect the actual product manifests and default Makefile/workflow scope, not only a synthetic fixture.
func TestRenderExplicitClusterWidePermissionsAndCoordinatedWorkloads(t *testing.T) {
	input := scopeProductInput(t)
	t.Run("real CLI and product manifests", func(t *testing.T) {
		output, diagnostic, err := scopeCLI(t, input, "--all-namespaces")
		if err != nil {
			t.Fatalf("explicit all-namespace package rejected by real CLI: %s", diagnostic)
		}
		scopeAssertClusterPackage(t, output)
	})
	t.Run("programmatic explicit all-namespace settings", func(t *testing.T) {
		settings := Settings{Image: "operator:scope-test", IngressClass: "scope-class"}
		selectAllNamespaces(t, &settings)
		original := append([]byte(nil), input...)
		output, err := Render(input, settings)
		if err != nil {
			t.Fatalf("explicit all-namespace renderer settings rejected: %v", err)
		}
		if !bytes.Equal(input, original) {
			t.Error("renderer modified source manifests")
		}
		scopeAssertClusterPackage(t, output)
		for _, namespaces := range [][]string{{"alpha"}, {}, {""}} {
			settings.Namespaces = namespaces
			if output, err := Render(input, settings); err == nil || len(output) != 0 {
				t.Error("programmatic mixed all-namespace and explicit namespace-list settings accepted")
			}
		}
	})
	t.Run("standard Makefile and CI explicitly select all namespaces", func(t *testing.T) {
		makefile, err := os.ReadFile("../../Makefile")
		if err != nil {
			t.Fatal("could not read product Makefile")
		}
		if !bytes.Contains(makefile, []byte("--all-namespaces")) {
			t.Error("standard render/package recipes have no explicit all-namespace selection")
		}
		defaults := map[string]string{}
		for _, line := range strings.Split(string(makefile), "\n") {
			if name, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "export "), "?="); ok {
				defaults[strings.TrimSpace(name)] = strings.TrimSpace(value)
			}
			if strings.Contains(line, "TARGET_NAMESPACES ?=") && strings.TrimSpace(strings.SplitN(line, "?=", 2)[1]) != "" {
				t.Error("standard Makefile still defaults to a fixed namespace list")
			}
		}
		recipes := 0
		for _, line := range strings.Split(string(makefile), "\n") {
			if !strings.HasPrefix(line, "\t") || !strings.Contains(line, "go run ./tools/package") {
				continue
			}
			recipes++
			// Permit a shared default flag variable instead of requiring
			// duplicate literals in the two actual renderer invocations.
			for name, value := range defaults {
				line = strings.ReplaceAll(line, "$("+name+")", value)
				line = strings.ReplaceAll(line, "$$"+name, value)
			}
			if !strings.Contains(line, "--all-namespaces") || strings.Contains(line, "--all-namespaces=false") || strings.Contains(line, "--namespaces") {
				t.Error("a standard render/package invocation does not explicitly select only all namespaces")
			}
		}
		if recipes != 2 {
			t.Error("could not verify both standard render and package renderer invocations")
		}
		workflow, err := os.ReadFile("../../../../.github/workflows/operator.yml")
		if err != nil {
			t.Fatal("could not read standard packaging workflow")
		}
		var pipeline map[string]any
		if err := yaml.Unmarshal(workflow, &pipeline); err != nil {
			t.Fatal("could not decode standard packaging workflow")
		}
		for _, raw := range packageMap(pipeline["jobs"]) {
			steps, _ := packageMap(raw)["steps"].([]any)
			for _, raw := range steps {
				step := packageMap(raw)
				run, _ := step["run"].(string)
				if !strings.Contains(run, "make package") {
					continue
				}
				env := packageMap(step["env"])
				if value := env["TARGET_NAMESPACES"]; value != nil && value != "" {
					t.Error("CI still overrides the standard package with a fixed namespace list")
				}
			}
		}
	})
}

func TestPackageScopeCLIRejectsMissingOrMixedSelection(t *testing.T) {
	input := scopeProductInput(t)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"no scope", nil},
		{"disabled all without restricted list", []string{"--all-namespaces=false"}},
		{"all with restricted list", []string{"--all-namespaces", "--namespaces=alpha"}},
		{"all with explicit empty list", []string{"--all-namespaces", "--namespaces="}},
		{"disabled all with restricted list", []string{"--all-namespaces=false", "--namespaces=alpha"}},
		{"empty restricted list", []string{"--namespaces="}},
		{"invalid restricted list", []string{"--namespaces=alpha,,beta"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, diagnostic, err := scopeCLI(t, input, tc.args...)
			if err == nil || len(output) != 0 || len(diagnostic) == 0 {
				t.Error("invalid scope must fail clearly without installation output")
			}
		})
	}
	t.Run("explicit restricted remains bounded", func(t *testing.T) {
		output, diagnostic, err := scopeCLI(t, input, "--namespaces=alpha,beta")
		if err != nil {
			t.Fatalf("explicit restricted CLI rejected: %s", diagnostic)
		}
		roles, bindings := map[string]int{}, map[string]int{}
		for _, object := range decodePackage(t, output) {
			meta := packageMap(object["metadata"])
			if packageMap(meta["labels"])[stageLabel] != "runtime" {
				continue
			}
			namespace, _ := meta["namespace"].(string)
			switch object["kind"] {
			case "ClusterRole", "ClusterRoleBinding":
				t.Error("restricted CLI widened runtime cluster permissions")
			case "Role":
				roles[namespace]++
				scopeExactRuntimeRules(t, object)
			case "RoleBinding":
				bindings[namespace]++
			case "Job", "Deployment":
				pod := packageMap(packageMap(packageMap(object["spec"])["template"])["spec"])
				args := packageMap(pod["containers"].([]any)[0])["args"].([]any)
				if packageFlag(args, "--namespaces") != "alpha,beta" {
					t.Error("restricted workload lost explicit namespace settings")
				}
			}
		}
		want := map[string]int{"alpha": 1, "beta": 1}
		if !reflect.DeepEqual(roles, want) || !reflect.DeepEqual(bindings, want) {
			t.Error("restricted package did not retain exact per-namespace permissions")
		}
	})
}
