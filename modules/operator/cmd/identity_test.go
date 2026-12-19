package main

import (
	"os"
	"strings"
	"testing"
)

// TestRejectInvalidBootstrapIdentityBeforeKubernetesSetup describes: Reject invalid bootstrap identity before Kubernetes setup
//
// Call cmd run with valid legacy namespace/ingress/bootstrap flags and synthetic all-or-none identity env. Invalid lifecycle identity fails safely before unavailable in-cluster configuration/client setup and does not leak raw values. All absent retains legacy startup; normal runtime does not consume bootstrap-only identity env. No network or real cluster. Later live packaged Job verifies positive env propagation, not this preflight alone.
func TestRejectInvalidBootstrapIdentityBeforeKubernetesSetup(t *testing.T) {
	// These process-global inputs must not be used from parallel tests. Empty
	// service discovery guarantees run stops before client creation or network.
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	originalArgs := os.Args
	t.Cleanup(func() { os.Args = originalArgs })
	keys := []string{"PAAS_INSTALLATION_ID", "PAAS_PACKAGE_SCHEMA", "PAAS_RELEASE_VERSION"}
	for _, key := range keys {
		value, present := os.LookupEnv(key)
		t.Cleanup(func() {
			if present {
				_ = os.Setenv(key, value)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
	const unavailable = "in-cluster Kubernetes configuration is unavailable"
	cases := []struct {
		name   string
		env    map[string]string
		reject bool
	}{
		{name: "all absent retains legacy startup"},
		{name: "installation only", env: map[string]string{keys[0]: "fixture-install"}, reject: true},
		{name: "all empty is not absent", env: map[string]string{keys[0]: "", keys[1]: "", keys[2]: ""}, reject: true},
		{name: "unsafe installation", env: map[string]string{keys[0]: "identity-private-fixture-marker\n", keys[1]: "1", keys[2]: "operator-v1.2.3"}, reject: true},
		{name: "unsupported schema", env: map[string]string{keys[0]: "fixture-install", keys[1]: "2", keys[2]: "operator-v1.2.3"}, reject: true},
		{name: "invalid release", env: map[string]string{keys[0]: "fixture-install", keys[1]: "1", keys[2]: "identity-private-fixture-marker"}, reject: true},
		{name: "valid identity reaches Kubernetes setup", env: map[string]string{keys[0]: "fixture-install", keys[1]: "1", keys[2]: "operator-v1.2.3"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, key := range keys {
				if err := os.Unsetenv(key); err != nil {
					t.Fatal("could not isolate identity environment")
				}
			}
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			os.Args = []string{"operator", "--bootstrap-only", "--namespaces=demo", "--ingress-class=fixture"}
			err := run()
			if err == nil {
				t.Fatal("startup unexpectedly succeeded without in-cluster configuration")
			}
			if strings.Contains(err.Error(), "identity-private-fixture-marker") || strings.ContainsAny(err.Error(), "\r\n") {
				t.Error("startup disclosed raw invalid identity input")
			}
			if tc.reject {
				if err.Error() == unavailable {
					t.Error("invalid bootstrap identity did not fail before Kubernetes configuration")
				}
			} else if err.Error() != unavailable {
				t.Error("optional or valid bootstrap identity changed unavailable-in-cluster behavior")
			}
		})
	}
	t.Run("normal runtime ignores bootstrap identity", func(t *testing.T) {
		for _, key := range keys {
			t.Setenv(key, "identity-private-fixture-marker")
		}
		os.Args = []string{"operator", "--namespaces=demo", "--ingress-class=fixture"}
		if err := run(); err == nil || err.Error() != unavailable {
			t.Error("normal runtime consumed bootstrap-only identity environment")
		}
	})
}
