package main

import (
	"os"
	"reflect"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

// TestKeepRawRuntimeManifestPermissionsCompatibleWithDefaultReconciliation describes: Keep raw runtime manifest permissions compatible with default reconciliation
//
// The source runtime Role must grant namespace-scoped Middleware cleanup get/list/watch/create/patch/delete because default HTTP reconciliation performs optional cleanup even with no base Ingress. No wildcard or controller write permissions. Historical operator-v0.1.0 release fixtures must remain frozen to historical permissions, not change the immutable release validator.
func TestKeepRawRuntimeManifestPermissionsCompatibleWithDefaultReconciliation(t *testing.T) {
	raw, err := os.ReadFile("../../config/rbac/role.yaml")
	if err != nil {
		t.Fatal("could not read source runtime Role")
	}
	var role rbacv1.Role
	if err := yaml.Unmarshal(raw, &role); err != nil {
		t.Fatal("could not decode source runtime Role")
	}
	if role.Kind != "Role" || role.Namespace != "phase1-acceptance" {
		t.Fatalf("expected namespace-scoped source Role, got kind=%q namespace=%q", role.Kind, role.Namespace)
	}

	wantMiddlewareVerbs := []string{"create", "delete", "get", "list", "patch", "watch"}
	gotMiddlewareVerbs := []string{}
	for _, rule := range role.Rules {
		if len(rule.NonResourceURLs) != 0 {
			t.Error("source runtime Role must not grant non-resource URL permissions")
		}
		for _, apiGroup := range rule.APIGroups {
			for _, resource := range rule.Resources {
				if apiGroup == "*" || resource == "*" {
					t.Error("source runtime Role must not grant wildcard permissions")
				}
				if apiGroup == "traefik.io" && resource == "middlewares" {
					gotMiddlewareVerbs = append(gotMiddlewareVerbs, rule.Verbs...)
				}
				if apiGroup == "networking.k8s.io" && resource == "ingressclasses" {
					for _, verb := range rule.Verbs {
						if verb == "create" || verb == "delete" || verb == "patch" || verb == "update" {
							t.Errorf("source runtime Role must not grant ingress class writes; found %q", verb)
						}
					}
				}
			}
		}
	}
	if !reflect.DeepEqual(gotMiddlewareVerbs, wantMiddlewareVerbs) {
		t.Errorf("source runtime Role Middleware verbs = %v, want exactly %v", gotMiddlewareVerbs, wantMiddlewareVerbs)
	}
}
