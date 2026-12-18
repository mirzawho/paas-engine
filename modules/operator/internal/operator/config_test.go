package operator

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseExplicitInstallationScope(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want Config
	}{
		{"explicit scope with defaults", []string{"--namespaces", "alpha,beta", "--ingress-class", "traefik"}, Config{
			Namespaces: []string{"alpha", "beta"}, IngressClassName: "traefik", NetworkMode: "http", TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt", CertDir: "/tmp/k8s-webhook-server/serving-certs", WebhookPort: 9443, HealthAddress: ":8081",
		}},
		{"trim deduplicate and custom settings", []string{"--namespaces", " alpha, beta,alpha ", "--ingress-class", "example.test", "--bootstrap-only", "--cert-dir", "/tmp/operator-certs", "--webhook-port", "8443", "--health-address", ":9090"}, Config{
			Namespaces: []string{"alpha", "beta"}, IngressClassName: "example.test", NetworkMode: "http", TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt", BootstrapOnly: true, CertDir: "/tmp/operator-certs", WebhookPort: 8443, HealthAddress: ":9090",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseConfig(tc.args)
			if err != nil {
				t.Fatalf("valid config rejected: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseConfig()=%#v; want %#v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing namespace list", []string{"--ingress-class", "traefik"}},
		{"missing ingress class", []string{"--namespaces", "alpha"}},
		{"empty network mode", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--network-mode="}},
		{"empty HTTP entrypoint", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--traefik-http-entrypoint="}},
		{"empty HTTPS entrypoint", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--traefik-https-entrypoint="}},
		{"empty certificate resolver", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--traefik-certificate-resolver="}},
		{"empty namespace entry", []string{"--namespaces", "alpha,,beta", "--ingress-class", "traefik"}},
		{"trailing empty namespace", []string{"--namespaces", "alpha,", "--ingress-class", "traefik"}},
		{"empty namespace list", []string{"--namespaces", " ", "--ingress-class", "traefik"}},
		{"invalid namespace", []string{"--namespaces", "private-namespace-marker/invalid", "--ingress-class", "traefik"}},
		{"namespace label too long", []string{"--namespaces", strings.Repeat("a", 64), "--ingress-class", "traefik"}},
		{"invalid ingress class", []string{"--namespaces", "alpha", "--ingress-class", "private-class-marker/invalid"}},
		{"empty certificate directory", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--cert-dir", ""}},
		{"zero webhook port", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--webhook-port", "0"}},
		{"negative webhook port", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--webhook-port", "-1"}},
		{"webhook port above maximum", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--webhook-port", "65536"}},
		{"invalid webhook port", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--webhook-port", "private-port-marker"}},
		{"invalid health address", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--health-address", "private-health-marker"}},
		{"zero health port", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--health-address", ":0"}},
		{"negative health port", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--health-address", ":-1"}},
		{"health port above maximum", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--health-address", ":65536"}},
		{"nonnumeric health port", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--health-address", ":bad"}},
		{"unknown flag", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "--private-unknown-marker"}},
		{"positional arguments rejected", []string{"--namespaces", "alpha", "--ingress-class", "traefik", "private-positional-marker"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(tc.args)
			if err == nil {
				t.Fatal("invalid installation settings accepted")
			}
			for _, marker := range []string{"private-namespace-marker", "private-class-marker", "private-port-marker", "private-health-marker", "private-unknown-marker", "private-positional-marker"} {
				if strings.Contains(err.Error(), marker) {
					t.Error("configuration error disclosed an input value")
				}
			}
		})
	}
}
