package operator

import (
	"testing"
)

func TestValidateSharedTraefikHTTPSRuntimeConfiguration(t *testing.T) {
	base := []string{"--namespaces", "example", "--ingress-class", "custom-edge"}
	parse := func(extra ...string) (Config, error) {
		t.Helper()
		return ParseConfig(append(append([]string{}, base...), extra...))
	}

	t.Run("HTTP defaults preserve existing configuration", func(t *testing.T) {
		got, err := parse()
		if err != nil {
			t.Fatalf("ParseConfig() rejected legacy HTTP configuration: %v", err)
		}
		if got.NetworkMode != "http" || got.TraefikHTTPEntrypoint != "web" ||
			got.TraefikHTTPSEntrypoint != "websecure" || got.TraefikCertificateResolver != "letsencrypt" {
			t.Errorf("HTTP CLI defaults=%#v; want http/web/websecure/letsencrypt", got)
		}
	})

	t.Run("HTTPS defaults and custom identifiers", func(t *testing.T) {
		got, err := parse("--network-mode", "traefik-https")
		if err != nil {
			t.Fatalf("ParseConfig() rejected HTTPS defaults: %v", err)
		}
		if got.NetworkMode != "traefik-https" ||
			got.TraefikHTTPEntrypoint != "web" ||
			got.TraefikHTTPSEntrypoint != "websecure" ||
			got.TraefikCertificateResolver != "letsencrypt" {
			t.Errorf("HTTPS configuration=%#v; want traefik-https/web/websecure/letsencrypt", got)
		}

		got, err = parse("--network-mode", "traefik-https",
			"--traefik-http-entrypoint", "public_http-1",
			"--traefik-https-entrypoint", "secure-2",
			"--traefik-certificate-resolver", "edge_resolver-1")
		if err != nil {
			t.Fatalf("ParseConfig() rejected valid custom identifiers: %v", err)
		}
		if got.TraefikHTTPEntrypoint != "public_http-1" ||
			got.TraefikHTTPSEntrypoint != "secure-2" ||
			got.TraefikCertificateResolver != "edge_resolver-1" {
			t.Errorf("custom HTTPS configuration was not retained: %#v", got)
		}
	})

	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{"unsupported mode", []string{"--network-mode", "tcp"}},
		{"empty HTTP entrypoint", []string{"--network-mode", "traefik-https", "--traefik-http-entrypoint="}},
		{"empty HTTPS entrypoint", []string{"--network-mode", "traefik-https", "--traefik-https-entrypoint="}},
		{"empty resolver", []string{"--network-mode", "traefik-https", "--traefik-certificate-resolver="}},
		{"entrypoints must differ", []string{"--network-mode", "traefik-https", "--traefik-http-entrypoint", "web", "--traefik-https-entrypoint", "web"}},
		{"reject comma-delimited identifier", []string{"--network-mode", "traefik-https", "--traefik-https-entrypoint", "web,other"}},
		{"reject annotation injection", []string{"--network-mode", "traefik-https", "--traefik-certificate-resolver", "resolver/key"}},
		{"reject leading punctuation", []string{"--network-mode", "traefik-https", "--traefik-http-entrypoint", "-web"}},
		{"reject identifier longer than 63", []string{"--network-mode", "traefik-https", "--traefik-certificate-resolver", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		{"reject HTTPS override in HTTP mode", []string{"--traefik-https-entrypoint", "secure"}},
		{"reject resolver override in HTTP mode", []string{"--traefik-certificate-resolver", "custom"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parse(tc.flags...); err == nil {
				t.Error("invalid HTTPS runtime configuration was accepted")
			}
		})
	}
}
