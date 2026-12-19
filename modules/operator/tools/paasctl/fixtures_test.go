package paasctl

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// These are synthetic Kubernetes objects, not a CLI-specific discovery response.
// Both list and named GETs, grouped resource names, short names, and -A/-n work.
// The deployment uses the existing package identity and stage label. The extra
// managed-by/version metadata and configuration ConfigMap describe a coherent
// CLI-owned installation fixture; tests do not prescribe how it must be queried.
// Network settings use the coordinated #36/#37 camelCase contract. These fixtures
// are not evidence of live HTTPS, resolver existence, or runtime integration.
type kubeObject map[string]any

func fakeGet(args, words []string) int {
	if len(words) == 0 {
		return fakeUnsupported(args)
	}
	kind, name, named := "", "", false
	resources := strings.Split(words[0], ",")
	if len(resources) == 1 && strings.Contains(resources[0], "/") {
		resources = strings.SplitN(resources[0], "/", 2)
		kind, name, named = canonicalKind(resources[0]), resources[1], true
		resources = resources[:1]
	} else if len(words) == 2 {
		kind, name, named = canonicalKind(resources[0]), words[1], true
	} else if len(words) > 2 {
		return fakeUnsupported(args)
	}
	wanted := map[string]bool{}
	for _, resource := range resources {
		value := canonicalKind(resource)
		if value == "" {
			return fakeUnsupported(args)
		}
		wanted[value] = true
	}
	if wanted["IngressClass"] && os.Getenv("PAASCTL_TEST_INGRESS") == "forbidden" {
		fmt.Fprintln(os.Stderr, `Error from server (Forbidden): ingressclasses.networking.k8s.io is forbidden: synthetic access denied`)
		return 1
	}
	if kind := os.Getenv("PAASCTL_TEST_FORBIDDEN_KIND"); kind != "" && wanted[kind] {
		fmt.Fprintf(os.Stderr, "Error from server (Forbidden): synthetic read denied for %s\n", kind)
		return 1
	}
	namespace := flagValue(args, "--namespace")
	if namespace == "" {
		namespace = flagValue(args, "-n")
	}
	var items []kubeObject
	for _, object := range fixtureObjects() {
		metadata := object["metadata"].(map[string]any)
		if !wanted[object["kind"].(string)] ||
			(named && (object["kind"] != kind || metadata["name"] != name)) ||
			(namespace != "" && metadata["namespace"] != nil && metadata["namespace"] != namespace) {
			continue
		}
		items = append(items, object)
	}
	if named {
		if len(items) == 0 {
			if containsArg(args, "--ignore-not-found") || containsArg(args, "--ignore-not-found=true") {
				return 0
			}
			fmt.Fprintf(os.Stderr, "Error from server (NotFound): %s %q not found\n", kind, name)
			return 1
		}
		_ = json.NewEncoder(os.Stdout).Encode(items[0])
		return 0
	}
	if items == nil {
		items = []kubeObject{}
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"apiVersion": "v1", "kind": "List", "items": items})
	return 0
}

func canonicalKind(resource string) string {
	resource = strings.SplitN(resource, ".", 2)[0]
	switch strings.ToLower(resource) {
	case "ingressclass", "ingressclasses":
		return "IngressClass"
	case "deploy", "deployment", "deployments":
		return "Deployment"
	case "cm", "configmap", "configmaps":
		return "ConfigMap"
	case "ns", "namespace", "namespaces":
		return "Namespace"
	case "crd", "customresourcedefinition", "customresourcedefinitions":
		return "CustomResourceDefinition"
	case "application", "applications":
		return "Application"
	case "sa", "serviceaccount", "serviceaccounts":
		return "ServiceAccount"
	case "svc", "service", "services":
		return "Service"
	case "role", "roles":
		return "Role"
	case "rolebinding", "rolebindings":
		return "RoleBinding"
	case "clusterrole", "clusterroles":
		return "ClusterRole"
	case "clusterrolebinding", "clusterrolebindings":
		return "ClusterRoleBinding"
	case "job", "jobs":
		return "Job"
	case "pod", "pods":
		return "Pod"
	case "validatingwebhookconfiguration", "validatingwebhookconfigurations":
		return "ValidatingWebhookConfiguration"
	}
	return ""
}

func fixtureObjects() []kubeObject {
	ingress := os.Getenv("PAASCTL_TEST_INGRESS")
	class := func(name, controller string, isDefault bool) kubeObject {
		annotations := map[string]any{}
		if isDefault {
			annotations["ingressclass.kubernetes.io/is-default-class"] = "true"
		}
		return kubeObject{
			"apiVersion": "networking.k8s.io/v1", "kind": "IngressClass",
			"metadata": map[string]any{"name": name, "annotations": annotations},
			"spec":     map[string]any{"controller": controller},
		}
	}
	var objects []kubeObject
	switch ingress {
	case "none", "forbidden":
	case "many":
		objects = append(objects, class("edge-main", "traefik.io/ingress-controller", true),
			class("edge-other", "k8s.io/ingress-nginx", false))
	case "misleading":
		objects = append(objects, class("traefik", "k8s.io/ingress-nginx", false))
	default:
		objects = append(objects, class("edge-main", "traefik.io/ingress-controller", false))
	}
	// An available Middleware API is a fixture prerequisite, not proof of a
	// working Traefik deployment. Runtime/package behavior belongs to #36/#37.
	objects = append(objects, kubeObject{
		"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
		"metadata": map[string]any{"name": "middlewares.traefik.io"},
		"spec": map[string]any{
			"group": "traefik.io", "scope": "Namespaced",
			"names":    map[string]any{"kind": "Middleware", "plural": "middlewares", "singular": "middleware"},
			"versions": []any{map[string]any{"name": "v1alpha1", "served": true, "storage": true}},
		},
		"status": map[string]any{"conditions": []any{map[string]any{"type": "Established", "status": "True"}}},
	})
	state := os.Getenv("PAASCTL_TEST_INSTALLATION")
	if state == "" || state == "absent" {
		return objects
	}
	makeObject := func(apiVersion, kind, namespace, name, stage string) kubeObject {
		metadata := map[string]any{
			"name": name, "labels": map[string]any{
				"paas.mhmirzaei.ir/install-stage": stage, "app.kubernetes.io/managed-by": "paasctl",
				"app.kubernetes.io/name": "operator", "app.kubernetes.io/version": "operator-v1.2.3",
			},
			"annotations": map[string]any{"paas.mhmirzaei.ir/version": "operator-v1.2.3"},
		}
		if namespace != "" {
			metadata["namespace"] = namespace
		}
		return kubeObject{"apiVersion": apiVersion, "kind": kind, "metadata": metadata}
	}
	namespace := makeObject("v1", "Namespace", "", "paas-system", "bootstrap")
	namespace["status"] = map[string]any{"phase": "Active"}
	crd := makeObject("apiextensions.k8s.io/v1", "CustomResourceDefinition", "", "applications.paas.mhmirzaei.ir", "bootstrap")
	crd["spec"] = map[string]any{
		"group": "paas.mhmirzaei.ir", "scope": "Namespaced",
		"names":    map[string]any{"plural": "applications", "singular": "application", "kind": "Application"},
		"versions": []any{map[string]any{"name": "v1alpha1", "served": true, "storage": true}},
	}
	crd["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Established", "status": "True"}}}
	objects = append(objects, namespace, crd)
	if state == "retained-only" {
		return objects
	}
	if remnants := clusterRemnants(state); remnants != nil {
		return append(objects, remnants...)
	}
	configuration := map[string]any{
		"ingressClass": "edge-main", "networkMode": "http", "traefikHttpEntrypoint": "web",
		"traefikHttpsEntrypoint": "websecure", "traefikCertificateResolver": "letsencrypt", "namespaces": []string{"demo"},
	}
	// F6 test-only variants alter this persisted field while keeping the
	// installation record, version and ready Deployment otherwise unchanged.
	if storedClass, override := storedClassFixture(state); override {
		configuration["ingressClass"] = storedClass
	}
	if state != "conflict" {
		record := makeObject("v1", "ConfigMap", "paas-system", "paasctl-installation", "runtime")
		record["data"] = map[string]any{
			"schemaVersion": "1", "version": "operator-v1.2.3", "installedVersion": "operator-v1.2.3",
			"configuration": mustJSON(configuration), "ingressClass": configuration["ingressClass"], "networkMode": "http",
			"namespaces": "demo", "completedStages": `["bootstrap","runtime"]`,
		}
		if state == "partial" {
			record["data"].(map[string]any)["completedStages"] = `["bootstrap"]`
		}
		objects = append(objects, record)
	}
	if state == "partial" {
		return objects
	}
	deployment := makeObject("apps/v1", "Deployment", "paas-system", "operator", "runtime")
	labels := map[string]any{"app.kubernetes.io/name": "operator"}
	container := map[string]any{
		"name": "operator", "image": "ghcr.io/example/paas-operator:operator-v1.2.3",
		"args": []string{"--namespaces=demo", "--ingress-class=edge-main"},
	}
	deployment["spec"] = map[string]any{
		"replicas": 1, "selector": map[string]any{"matchLabels": labels},
		"template": map[string]any{"metadata": map[string]any{"labels": labels}, "spec": map[string]any{
			"serviceAccountName": "operator", "containers": []any{container},
		}},
	}
	deployment["metadata"].(map[string]any)["generation"] = 2
	if state == "terminating" {
		deployment["metadata"].(map[string]any)["deletionTimestamp"] = "2026-01-01T00:00:00Z"
		deployment["metadata"].(map[string]any)["finalizers"] = []string{"example.test/hold"}
	}
	available, ready, condition := 1, 1, "True"
	if state == "not-ready" || state == "conflict" {
		available, ready, condition = 0, 0, "False"
	}
	deployment["status"] = map[string]any{
		"observedGeneration": 2, "replicas": 1, "updatedReplicas": 1,
		"availableReplicas": available, "readyReplicas": ready,
		"conditions": []any{map[string]any{"type": "Available", "status": condition}},
	}
	if state == "conflict" {
		metadata := deployment["metadata"].(map[string]any)
		metadata["labels"] = map[string]any{"app.kubernetes.io/managed-by": "someone-else"}
		metadata["annotations"] = map[string]any{}
		container["image"] = "example.invalid/unowned:0.9.0"
		return append(objects, deployment)
	}
	objects = append(objects, deployment)
	for _, entry := range []struct{ api, kind, namespace, name, stage string }{
		{"v1", "ServiceAccount", "paas-system", "operator", "runtime"},
		{"v1", "ServiceAccount", "paas-system", "operator-bootstrap", "bootstrap"},
		{"v1", "Service", "paas-system", "operator-webhook", "runtime"},
		{"rbac.authorization.k8s.io/v1", "ClusterRole", "", "operator-bootstrap", "bootstrap"},
		{"rbac.authorization.k8s.io/v1", "ClusterRoleBinding", "", "operator-bootstrap", "bootstrap"},
		{"rbac.authorization.k8s.io/v1", "Role", "paas-system", "operator-bootstrap", "bootstrap"},
		{"rbac.authorization.k8s.io/v1", "RoleBinding", "paas-system", "operator-bootstrap", "bootstrap"},
		{"rbac.authorization.k8s.io/v1", "Role", "demo", "operator", "runtime"},
		{"rbac.authorization.k8s.io/v1", "RoleBinding", "demo", "operator", "runtime"},
		{"batch/v1", "Job", "paas-system", "operator-bootstrap", "bootstrap"},
	} {
		object := makeObject(entry.api, entry.kind, entry.namespace, entry.name, entry.stage)
		if entry.kind == "Job" {
			object["status"] = map[string]any{"succeeded": 1}
		}
		objects = append(objects, object)
	}
	for _, name := range []string{"one", "two", "untouched"} {
		objects = append(objects, kubeObject{
			"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application",
			"metadata": map[string]any{"namespace": "demo", "name": name},
			"spec":     map[string]any{"image": "nginx:latest", "resources": map[string]any{"cpu": "100m", "memory": "128Mi"}},
		})
	}
	return objects
}

// Known cluster-scoped identities are independent of the namespaced installation
// record. Stage labels/linkage describe remnants, not permission to adopt/delete.
func clusterRemnants(state string) []kubeObject {
	role := kubeObject{
		"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
		"metadata": map[string]any{"name": "operator-bootstrap", "labels": map[string]any{
			"paas.mhmirzaei.ir/install-stage": "bootstrap",
		}},
		"rules": []any{
			map[string]any{"apiGroups": []string{""}, "resources": []string{"namespaces"}, "verbs": []string{"get", "create"}},
			map[string]any{"apiGroups": []string{"admissionregistration.k8s.io"},
				"resources": []string{"validatingwebhookconfigurations"}, "verbs": []string{"create"}},
			map[string]any{"apiGroups": []string{"admissionregistration.k8s.io"},
				"resources": []string{"validatingwebhookconfigurations"}, "resourceNames": []string{"operator-validating-webhook"},
				"verbs": []string{"get", "update", "patch"}},
		},
	}
	binding := kubeObject{
		"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRoleBinding",
		"metadata": map[string]any{"name": "operator-bootstrap", "labels": map[string]any{
			"paas.mhmirzaei.ir/install-stage": "bootstrap",
		}},
		"roleRef": map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "operator-bootstrap"},
		"subjects": []any{map[string]any{
			"kind": "ServiceAccount", "name": "operator-bootstrap", "namespace": "paas-system",
		}},
	}
	webhook := kubeObject{
		"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingWebhookConfiguration",
		"metadata": map[string]any{"name": "operator-validating-webhook"},
		"webhooks": []any{map[string]any{
			"name": "applications.paas.mhmirzaei.ir", "admissionReviewVersions": []string{"v1"},
			"failurePolicy": "Fail", "sideEffects": "None",
			"clientConfig": map[string]any{"service": map[string]any{
				"name": "operator-webhook", "namespace": "paas-system", "path": "/validate-application", "port": 443,
			}},
			"rules": []any{map[string]any{
				"apiGroups": []string{"paas.mhmirzaei.ir"}, "apiVersions": []string{"v1alpha1"},
				"operations": []string{"CREATE", "UPDATE"}, "resources": []string{"applications"}, "scope": "Namespaced",
			}},
		}},
	}
	var selected kubeObject
	switch state {
	case "orphan-role", "foreign-role":
		selected = role
	case "orphan-binding", "foreign-binding":
		selected = binding
	case "orphan-webhook", "foreign-webhook":
		selected = webhook
	case "unrelated-cluster-resources":
		role["metadata"].(map[string]any)["name"] = "unrelated-reader"
		binding["metadata"].(map[string]any)["name"] = "unrelated-binding"
		binding["roleRef"].(map[string]any)["name"] = "unrelated-reader"
		binding["subjects"].([]any)[0].(map[string]any)["namespace"] = "unrelated-system"
		webhook["metadata"].(map[string]any)["name"] = "unrelated-validation"
		service := webhook["webhooks"].([]any)[0].(map[string]any)["clientConfig"].(map[string]any)["service"].(map[string]any)
		service["namespace"], service["name"] = "unrelated-system", "unrelated-webhook"
		return []kubeObject{role, binding, webhook}
	default:
		return nil
	}
	if strings.HasPrefix(state, "foreign-") {
		selected["metadata"].(map[string]any)["labels"] = map[string]any{"app.kubernetes.io/managed-by": "someone-else"}
		if state == "foreign-binding" {
			binding["subjects"].([]any)[0].(map[string]any)["namespace"] = "foreign-system"
		}
		if state == "foreign-webhook" {
			webhook["webhooks"].([]any)[0].(map[string]any)["clientConfig"].(map[string]any)["service"].(map[string]any)["namespace"] = "foreign-system"
		}
	}
	return []kubeObject{selected}
}
