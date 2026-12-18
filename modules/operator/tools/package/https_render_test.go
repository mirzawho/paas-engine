package main

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestRenderEffectiveSharedHTTPSSettingsAndLeastPrivilegeInstallation(t *testing.T) {
	tests := []struct {
		name     string
		settings Settings
		expected map[string]string
	}{
		{
			name:     "HTTP defaults",
			settings: Settings{Image: "registry.example/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Namespaces: []string{"alpha"}, IngressClass: "fixture"},
			expected: map[string]string{"--network-mode": "http", "--traefik-http-entrypoint": "web", "--traefik-https-entrypoint": "websecure", "--traefik-certificate-resolver": "letsencrypt"},
		},
		{
			name: "HTTP accepts explicit HTTPS flag defaults",
			settings: Settings{
				Image: "registry.example/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Namespaces: []string{"alpha"}, IngressClass: "fixture",
				NetworkMode: "http", TraefikHTTPEntrypoint: "web", TraefikHTTPSEntrypoint: "websecure", TraefikCertificateResolver: "letsencrypt",
			},
			expected: map[string]string{"--network-mode": "http", "--traefik-http-entrypoint": "web", "--traefik-https-entrypoint": "websecure", "--traefik-certificate-resolver": "letsencrypt"},
		},
		{
			name: "HTTPS omitted defaults",
			settings: Settings{
				Image: "registry.example/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Namespaces: []string{"alpha"}, IngressClass: "fixture",
				NetworkMode: "traefik-https",
			},
			expected: map[string]string{"--network-mode": "traefik-https", "--traefik-http-entrypoint": "web", "--traefik-https-entrypoint": "websecure", "--traefik-certificate-resolver": "letsencrypt"},
		},
		{
			name: "custom HTTPS settings",
			settings: Settings{
				Image: "registry.example/operator@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Namespaces: []string{"alpha"}, IngressClass: "fixture",
				NetworkMode: "traefik-https", TraefikHTTPEntrypoint: "clear", TraefikHTTPSEntrypoint: "secure", TraefikCertificateResolver: "local-ca",
			},
			expected: map[string]string{"--network-mode": "traefik-https", "--traefik-http-entrypoint": "clear", "--traefik-https-entrypoint": "secure", "--traefik-certificate-resolver": "local-ca"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Replace(packageFixture,
				"args: [--bootstrap-only, --namespaces=phase1-acceptance, --ingress-class=fixture]",
				"args: [--bootstrap-only, --namespaces, stale-bootstrap, --network-mode=http, --traefik-http-entrypoint=stale, --traefik-https-entrypoint, stale-secure, --traefik-certificate-resolver=stale, --ingress-class=fixture]", 1)
			input = strings.Replace(input,
				"args: [--namespaces=phase1-acceptance, --ingress-class=fixture]",
				"args: [--namespaces=stale-runtime, --network-mode, http, --traefik-http-entrypoint=stale, --traefik-https-entrypoint, stale-secure, --traefik-certificate-resolver=stale, --ingress-class=fixture]", 1)

			output, err := Render([]byte(input), tc.settings)
			if err != nil {
				t.Fatalf("Render rejected valid settings: %v", err)
			}
			var jobArgs, deploymentArgs []any
			for _, obj := range decodePackage(t, output) {
				if obj["kind"] != "Job" && obj["kind"] != "Deployment" {
					continue
				}
				pod := packageMap(packageMap(obj["spec"])["template"])["spec"]
				containers, _ := packageMap(pod)["containers"].([]any)
				args, _ := packageMap(containers[0])["args"].([]any)
				if packageMap(containers[0])["image"] != tc.settings.Image {
					t.Errorf("%s image = %v, want digest reference", obj["kind"], packageMap(containers[0])["image"])
				}
				if obj["kind"] == "Job" {
					jobArgs = args
				} else {
					deploymentArgs = args
				}
			}
			if len(jobArgs) == 0 || len(deploymentArgs) == 0 {
				t.Fatal("rendered package omitted bootstrap or runtime arguments")
			}
			for _, args := range [][]any{jobArgs, deploymentArgs} {
				for flag, want := range tc.expected {
					if got := packageFlag(args, flag); got != want {
						t.Errorf("%s = %q, want %q", flag, got, want)
					}
				}
				for _, stale := range []string{"stale-bootstrap", "stale-runtime", "stale", "stale-secure"} {
					for _, arg := range args {
						if arg == stale || strings.HasPrefix(arg.(string), "--") && strings.HasSuffix(arg.(string), "="+stale) {
							t.Errorf("stale flag value %q remained in rendered arguments", stale)
						}
					}
				}
			}

			for _, obj := range decodePackage(t, output) {
				if obj["kind"] != "Role" && obj["kind"] != "ClusterRole" {
					continue
				}
				for _, raw := range packageMap(obj)["rules"].([]any) {
					rule := packageMap(raw)
					for _, field := range []string{"apiGroups", "resources", "verbs"} {
						for _, value := range rule[field].([]any) {
							if value == "*" {
								t.Errorf("%s contains wildcard %s", obj["kind"], field)
							}
						}
					}
				}
			}
			assertMiddlewareCleanupRights(t, decodePackage(t, output))
			assertSelectedClassPermission(t, decodePackage(t, output), tc.settings.NetworkMode == "traefik-https", tc.settings.IngressClass)
		})
	}

	for _, tc := range []struct {
		name    string
		changes func(*Settings)
	}{
		{"whitespace HTTPS entrypoint", func(s *Settings) { s.NetworkMode = "traefik-https"; s.TraefikHTTPSEntrypoint = " " }},
		{"invalid token", func(s *Settings) { s.NetworkMode = "traefik-https"; s.TraefikCertificateResolver = "resolver,inject" }},
		{"equal entrypoints", func(s *Settings) {
			s.NetworkMode = "traefik-https"
			s.TraefikHTTPEntrypoint, s.TraefikHTTPSEntrypoint = "same", "same"
		}},
		{"custom HTTP entrypoint in HTTP mode", func(s *Settings) { s.TraefikHTTPEntrypoint = "custom" }},
		{"custom HTTPS entrypoint in HTTP mode", func(s *Settings) { s.TraefikHTTPSEntrypoint = "custom" }},
		{"custom resolver in HTTP mode", func(s *Settings) { s.TraefikCertificateResolver = "custom" }},
		{"unsupported mode", func(s *Settings) { s.NetworkMode = "other" }},
	} {
		t.Run("reject "+tc.name, func(t *testing.T) {
			settings := Settings{Image: "operator:v1", Namespaces: []string{"alpha"}, IngressClass: "fixture"}
			tc.changes(&settings)
			out, err := Render([]byte(packageFixture), settings)
			if err == nil || len(out) != 0 {
				t.Fatalf("invalid settings must fail without output; err=%v", err)
			}
		})
	}

	t.Run("CLI rejects explicitly empty HTTPS entrypoint after flag parsing", func(t *testing.T) {
		oldArgs, oldStdin := os.Args, os.Stdin
		defer func() { os.Args, os.Stdin = oldArgs, oldStdin }()
		input, err := os.CreateTemp(t.TempDir(), "package-input-*.yaml")
		if err != nil {
			t.Fatal("could not create synthetic package input")
		}
		if _, err := input.WriteString(packageFixture); err != nil {
			t.Fatal("could not write synthetic package input")
		}
		if _, err := input.Seek(0, 0); err != nil {
			t.Fatal("could not rewind synthetic package input")
		}
		os.Stdin = input
		os.Args = []string{"package", "--image=operator:v1", "--namespaces=alpha", "--ingress-class=fixture", "--network-mode=traefik-https", "--traefik-https-entrypoint="}
		err = run()
		if err == nil || err.Error() == "invalid package renderer flags" {
			t.Fatalf("explicit empty entrypoint must parse as a supplied flag and fail settings validation; err=%v", err)
		}
	})
}

func assertMiddlewareCleanupRights(t *testing.T, objects []map[string]any) {
	t.Helper()
	foundNamespaceRole := false
	for _, obj := range objects {
		if obj["kind"] != "Role" {
			continue
		}
		foundNamespaceRole = true
		rules, _ := packageMap(obj)["rules"].([]any)
		for _, raw := range rules {
			rule := packageMap(raw)
			if !reflectStrings(rule["apiGroups"], "traefik.io") || !reflectStrings(rule["resources"], "middlewares") {
				continue
			}
			if !containsExactly(rule["verbs"], "get", "list", "watch", "create", "patch", "delete") {
				t.Errorf("runtime Middleware permissions must include exactly get/list/watch/create/patch/delete: %#v", rule["verbs"])
			}
			return
		}
	}
	if foundNamespaceRole {
		t.Error("rendered runtime namespace Roles lack Middleware cleanup permissions")
	}
}

func assertSelectedClassPermission(t *testing.T, objects []map[string]any, https bool, class string) {
	t.Helper()
	found := false
	for _, obj := range objects {
		if obj["kind"] != "ClusterRole" {
			continue
		}
		rules, _ := packageMap(obj)["rules"].([]any)
		for _, raw := range rules {
			rule := packageMap(raw)
			if !reflectStrings(rule["apiGroups"], "networking.k8s.io") || !reflectStrings(rule["resources"], "ingressclasses") {
				continue
			}
			found = true
			if !reflectStrings(rule["verbs"], "get") || !reflectStrings(rule["resourceNames"], class) {
				t.Errorf("selected IngressClass permission must be get-only and named %q", class)
			}
		}
	}
	if found != https {
		t.Errorf("selected IngressClass ClusterRole permission present=%v, want HTTPS mode=%v", found, https)
	}
}

func reflectStrings(value any, expected ...string) bool {
	values, ok := value.([]any)
	if !ok || len(values) != len(expected) {
		return false
	}
	want := append([]string(nil), expected...)
	got := make([]string, 0, len(values))
	for _, item := range values {
		s, ok := item.(string)
		if !ok {
			return false
		}
		got = append(got, s)
	}
	sort.Strings(want)
	sort.Strings(got)
	return reflect.DeepEqual(got, want)
}

func containsExactly(value any, expected ...string) bool {
	values, ok := value.([]any)
	if !ok || len(values) != len(expected) {
		return false
	}
	got := make(map[string]bool, len(values))
	for _, item := range values {
		s, ok := item.(string)
		if !ok || got[s] {
			return false
		}
		got[s] = true
	}
	for _, item := range expected {
		if !got[item] {
			return false
		}
	}
	return true
}
