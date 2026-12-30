//go:build e2e

package e2e

import (
	"os"
	"testing"
)

// Require the CI image fixture and its independently verified disposable kind cluster.
func deploymentFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_DISPOSABLE") != "true" || os.Getenv("TEST_CONTEXT") == "" || os.Getenv("TEST_CONTEXT") != os.Getenv("PAAS_RBAC_E2E_CONTEXT") || os.Getenv("OPERATOR_IMAGE") == "" || os.Getenv("OPERATOR_IMAGE") != os.Getenv("IMAGE") {
		t.Fatal("explicit disposable fixture context and loaded operator image required")
	}
}
