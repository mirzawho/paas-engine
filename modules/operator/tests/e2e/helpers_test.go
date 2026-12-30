//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"os"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"testing"
)

// Require the CI image fixture and its independently verified disposable kind cluster.
func deploymentFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_DISPOSABLE") != "true" || os.Getenv("TEST_CONTEXT") == "" || os.Getenv("TEST_CONTEXT") != os.Getenv("PAAS_RBAC_E2E_CONTEXT") || os.Getenv("OPERATOR_IMAGE") == "" || os.Getenv("OPERATOR_IMAGE") != os.Getenv("IMAGE") {
		t.Fatal("explicit disposable fixture context and loaded operator image required")
	}
}

// Controller-runtime logs an Application object alongside the lower-case
// application field. Match the exact JSON keys to avoid case-folding the two.
func matchesReconciliation(line string, target *unstructured.Unstructured, message string) bool {
	var record struct {
		ControllerObject json.RawMessage `json:"Application"`
		Msg              string          `json:"msg"`
		Namespace        string          `json:"namespace"`
		Application      string          `json:"application"`
		Generation       int64           `json:"generation"`
	}
	return json.Unmarshal([]byte(line), &record) == nil && record.Msg == message && record.Namespace == target.GetNamespace() && record.Application == target.GetName() && record.Generation == target.GetGeneration()
}

func TestReconciliationLog(t *testing.T) {
	target := &unstructured.Unstructured{}
	target.SetNamespace("project")
	target.SetName("app")
	target.SetGeneration(2)
	var buf bytes.Buffer
	log := zap.New(zap.UseDevMode(false), zap.WriteTo(&buf)).WithValues("Application", map[string]string{"name": "app", "namespace": "project"}, "namespace", "project", "name", "app")
	log.Info("control missing", "namespace", "project", "application", "app", "generation", int64(2))
	if !matchesReconciliation(buf.String(), target, "control missing") {
		t.Fatal("could not identify the reconciled Application generation")
	}
	target.SetGeneration(3)
	if matchesReconciliation(buf.String(), target, "control missing") {
		t.Fatal("accepted a stale generation")
	}
}
