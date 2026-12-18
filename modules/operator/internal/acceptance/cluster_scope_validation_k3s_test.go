//go:build integration && k3s

package acceptance

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

const (
	scopeValidationImage      = "paas-engine/operator:1111111111111111111111111111111111111111" // synthetic, never built or published
	scopeValidationChild      = "ISSUE34_OFFLINE_PACKAGE_VALIDATION_CHILD"
	scopeAggregationRejection = "packaged permission rules must not use aggregation"
)

// This named suite is entirely offline despite sharing the live suite's build
// tags. It never calls newScopeHarness, loads kubeconfig or creates API clients.
// Prerequisites: cached Go dependencies and bin/kustomize-v5.8.3. The manifest
// is freshly built from config/default and tools/package, not bin/install.yaml.
func TestRejectAggregatedRuntimeRolesBeforeScopeFixtureWrites(t *testing.T) {
	if os.Getenv(scopeValidationChild) == "1" {
		const limit = 8 << 20
		body, err := io.ReadAll(io.LimitReader(os.Stdin, limit+1))
		if err != nil || len(body) == 0 || len(body) > limit {
			t.Fatal("offline validation child input unavailable or exceeds bound")
		}
		scopePackage(t, body, scopeValidationImage)
		t.Log("offline scopePackage accepted input")
		return
	}

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal("operator module location unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	kustomize := filepath.Join(root, "bin", "kustomize-v5.8.3")
	version := exec.CommandContext(ctx, kustomize, "version")
	version.Env = scopeValidationEnvironment(false)
	version.Dir = root
	if output, err := version.Output(); err != nil || strings.TrimSpace(string(output)) != "v5.8.3" {
		t.Fatal("offline validation requires existing pinned kustomize v5.8.3; no tools are installed")
	}
	build := exec.CommandContext(ctx, kustomize, "build", "config/default")
	build.Env = scopeValidationEnvironment(false)
	build.Dir = root
	input, err := build.Output()
	if err != nil {
		t.Fatal("offline standard Kustomize input build failed")
	}
	render := exec.CommandContext(ctx, "go", "run", "./tools/package", "--image", scopeValidationImage, "--all-namespaces", "--ingress-class", "traefik")
	render.Env = scopeValidationEnvironment(false)
	render.Dir = root
	render.Stdin = bytes.NewReader(input)
	body, err := render.Output()
	if err != nil {
		t.Fatal("offline standard all-namespace package rendering failed")
	}
	// The positive control is the actual current standard package. If it does
	// not pass, do not misclassify an unrelated rendering/setup error as RED.
	objects := scopePackage(t, body, scopeValidationImage)
	t.Log("fresh standard rendered package accepted by scopePackage")

	for _, roleName := range []string{"operator", "operator-bootstrap"} {
		for _, populated := range []bool{true, false} {
			variant := "empty-nonnil"
			if populated {
				variant = "selector"
			}
			t.Run(roleName+"/"+variant, func(t *testing.T) {
				var payload bytes.Buffer
				mutated := 0
				for _, original := range objects {
					object := original.DeepCopy()
					if object.GetKind() == "ClusterRole" && object.GetName() == roleName {
						aggregation := map[string]any{}
						if populated {
							aggregation["clusterRoleSelectors"] = []any{map[string]any{
								"matchLabels": map[string]any{"acceptance.paas.mhmirzaei.ir/synthetic": "aggregate"},
							}}
						}
						// Keep the genuine rules and every other field unchanged:
						// checking Rules alone must not accept this mutation.
						object.Object["aggregationRule"] = aggregation
						mutated++
					}
					encoded, err := yaml.Marshal(object.Object)
					if err != nil {
						t.Fatal("offline mutation encoding failed")
					}
					payload.WriteString("---\n")
					payload.Write(encoded)
				}
				if mutated != 1 {
					t.Fatal("standard package must contain exactly one selected ClusterRole")
				}

				executable, err := os.Executable()
				if err != nil {
					t.Fatal("offline child executable unavailable")
				}
				childCtx, childCancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer childCancel()
				child := exec.CommandContext(childCtx, executable,
					"-test.run=^TestRejectAggregatedRuntimeRolesBeforeScopeFixtureWrites$", "-test.count=1", "-test.v")
				child.Env = scopeValidationEnvironment(true)
				child.Stdin = bytes.NewReader(payload.Bytes())
				output, err := child.CombinedOutput()
				if err == nil {
					t.Fatal("scopePackage accepted a nonnil aggregationRule with unchanged ordinary rules")
				}
				var exit *exec.ExitError
				if childCtx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 ||
					!bytes.Contains(output, []byte(scopeAggregationRejection)) {
					t.Fatal("offline child did not fail at the expected aggregation guard")
				}
			})
		}
	}
}

func scopeValidationEnvironment(child bool) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GOTOOLCHAIN", "GOPROXY", "GOSUMDB", scopeValidationChild:
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off")
	if child {
		env = append(env, scopeValidationChild+"=1")
	}
	return env
}
