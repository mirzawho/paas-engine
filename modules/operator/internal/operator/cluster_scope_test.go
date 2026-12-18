package operator

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// TestParseExplicitAllNamespaceScopeWithoutWideningRestrictedSettings describes: Parse explicit all namespace scope without widening restricted settings
//
// Issue #34 AC-1 and AC-9: --all-namespaces plus a valid ingress class enables cluster-wide mode. A missing scope, an explicitly empty restricted list, invalid namespace entries, and simultaneous all-namespace and restricted inputs are rejected without echoing input values. Existing explicit nonempty restricted lists retain trim/deduplicate semantics. Programmatic Manager configuration must enforce the same scope distinction.
func TestParseExplicitAllNamespaceScopeWithoutWideningRestrictedSettings(t *testing.T) {
	for _, args := range [][]string{
		{"--all-namespaces", "--ingress-class", "test-class"},
		{"--all-namespaces=true", "--ingress-class", " test-class "},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			config, err := ParseConfig(args)
			if err != nil {
				t.Fatalf("explicit all-namespace scope rejected: %v", err)
			}
			if !allNamespacesSetting(t, config) || len(config.Namespaces) != 0 {
				t.Error("all-namespace mode must be explicit and must not invent a restricted list")
			}
			want := Config{IngressClassName: "test-class", CertDir: "/tmp/k8s-webhook-server/serving-certs", WebhookPort: 9443, HealthAddress: ":8081",
				NetworkMode: "http", TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt"}
			setAllNamespacesSetting(t, &want, true)
			if !reflect.DeepEqual(config, want) {
				t.Error("all-namespace selection changed unrelated configuration defaults")
			}
		})
	}
	t.Run("all namespace custom settings", func(t *testing.T) {
		got, err := ParseConfig([]string{"--all-namespaces", "--ingress-class", "example.test", "--bootstrap-only", "--cert-dir", "/tmp/operator-certs", "--webhook-port", "8443", "--health-address", ":9090"})
		if err != nil {
			t.Fatalf("valid all-namespace custom settings rejected: %v", err)
		}
		want := Config{IngressClassName: "example.test", BootstrapOnly: true, CertDir: "/tmp/operator-certs", WebhookPort: 8443, HealthAddress: ":9090",
			NetworkMode: "http", TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt"}
		setAllNamespacesSetting(t, &want, true)
		if !reflect.DeepEqual(got, want) {
			t.Error("all-namespace mode did not preserve custom settings")
		}
	})
	t.Run("restricted list keeps old Config values", func(t *testing.T) {
		got, err := ParseConfig([]string{"--namespaces", " alpha, beta,alpha ", "--ingress-class", "test-class"})
		if err != nil {
			t.Fatalf("existing restricted configuration rejected: %v", err)
		}
		want := Config{Namespaces: []string{"alpha", "beta"}, IngressClassName: "test-class", CertDir: "/tmp/k8s-webhook-server/serving-certs", WebhookPort: 9443, HealthAddress: ":8081",
			NetworkMode: "http", TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt"}
		if !reflect.DeepEqual(got, want) {
			t.Error("restricted scope changed or silently became all-namespace mode")
		}
	})
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"absent scope", nil},
		{"false is not explicit all namespace scope", []string{"--all-namespaces=false"}},
		{"empty restricted scope", []string{"--namespaces="}},
		{"blank restricted scope", []string{"--namespaces", " "}},
		{"invalid restricted name", []string{"--namespaces", "synthetic-scope-marker/invalid"}},
		{"empty restricted entry", []string{"--namespaces", "alpha,,beta"}},
		{"trailing restricted entry", []string{"--namespaces", "alpha,"}},
		{"both scopes", []string{"--all-namespaces", "--namespaces", "alpha"}},
		{"both scopes reversed", []string{"--namespaces", "alpha", "--all-namespaces"}},
		{"false all flag with restricted scope", []string{"--all-namespaces=false", "--namespaces", "alpha"}},
		{"restricted scope before false all flag", []string{"--namespaces", "alpha", "--all-namespaces=false"}},
		{"all flag overwritten false with restricted scope", []string{"--all-namespaces=true", "--all-namespaces=false", "--namespaces", "alpha"}},
		{"all with explicitly empty list", []string{"--all-namespaces", "--namespaces="}},
		{"empty list before all", []string{"--namespaces=", "--all-namespaces"}},
		{"empty list overwritten", []string{"--namespaces=alpha", "--namespaces=", "--all-namespaces"}},
		{"all with blank list", []string{"--all-namespaces", "--namespaces", " "}},
		{"all with invalid restricted name", []string{"--all-namespaces", "--namespaces", "synthetic-scope-marker/invalid"}},
		{"malformed boolean", []string{"--all-namespaces=synthetic-scope-marker"}},
		{"all with invalid ingress", []string{"--all-namespaces", "--ingress-class=synthetic-scope-marker/invalid"}},
		{"all with empty cert directory", []string{"--all-namespaces", "--cert-dir="}},
		{"all with invalid webhook port", []string{"--all-namespaces", "--webhook-port=0"}},
		{"all with invalid health address", []string{"--all-namespaces", "--health-address=synthetic-scope-marker"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--ingress-class", "test-class"}, tc.args...)
			_, err := ParseConfig(args)
			if err == nil {
				t.Fatal("invalid scope/settings accepted")
			}
			if strings.Contains(err.Error(), "synthetic-scope-marker") {
				t.Error("configuration error disclosed an input value")
			}
		})
	}
	t.Run("all still requires ingress class", func(t *testing.T) {
		if _, err := ParseConfig([]string{"--all-namespaces"}); err == nil {
			t.Error("all-namespace mode bypassed required ingress class validation")
		}
	})
	for _, all := range []bool{false, true} {
		for _, mode := range []string{"http", "traefik-https"} {
			t.Run(fmt.Sprintf("scope=%t network=%s", all, mode), func(t *testing.T) {
				args := []string{"--namespaces=alpha,beta", "--ingress-class=test-class", "--network-mode=" + mode}
				want := Config{Namespaces: []string{"alpha", "beta"}, IngressClassName: "test-class", NetworkMode: mode,
					TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt",
					CertDir: "/tmp/k8s-webhook-server/serving-certs", WebhookPort: 9443, HealthAddress: ":8081"}
				if all {
					args[0] = "--all-namespaces"
					want.Namespaces = nil
					want.AllNamespaces = true
				}
				if mode == "traefik-https" {
					args = append(args, "--traefik-http-entrypoint=plain", "--traefik-https-entrypoint=secure", "--traefik-certificate-resolver=fixture-ca")
					want.TraefikHTTPEntrypoint, want.TraefikHTTPSEntrypoint, want.TraefikCertificateResolver = "plain", "secure", "fixture-ca"
				}
				got, err := ParseConfig(args)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatal("scope/network cross-product did not preserve complete normalized Config")
				}
				if _, err := ParseConfig(append(args, "--namespaces=extra", "--all-namespaces")); err == nil {
					t.Error("network selection bypassed mutually exclusive scope validation")
				}
				if mode == "http" {
					if _, err := ParseConfig(append(args, "--traefik-http-entrypoint=custom")); err == nil {
						t.Error("HTTP accepted nondefault network settings")
					}
				}
			})
		}
	}
}

// Reflection keeps this test contract compilable on the pre-feature baseline.
// A missing field is an interface prerequisite, not behavioral Manager RED.
func allNamespacesSetting(t *testing.T, config Config) bool {
	t.Helper()
	field := reflect.ValueOf(config).FieldByName("AllNamespaces")
	if !field.IsValid() || field.Kind() != reflect.Bool {
		t.Fatal("missing interface: Config.AllNamespaces bool")
	}
	return field.Bool()
}

func setAllNamespacesSetting(t *testing.T, config *Config, enabled bool) {
	t.Helper()
	field := reflect.ValueOf(config).Elem().FieldByName("AllNamespaces")
	if !field.IsValid() || field.Kind() != reflect.Bool || !field.CanSet() {
		t.Fatal("missing interface: Config.AllNamespaces bool")
	}
	field.SetBool(enabled)
}
