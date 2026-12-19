package main

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

var identityEnvironmentOrder = []string{"PAAS_INSTALLATION_ID", "PAAS_PACKAGE_SCHEMA", "PAAS_RELEASE_VERSION"}

func identityEnvironment(options Options) map[string]string {
	return map[string]string{
		"PAAS_INSTALLATION_ID": "INSTALLATION_ID", "PAAS_PACKAGE_SCHEMA": "1", "PAAS_RELEASE_VERSION": options.Version,
	}
}

func lifecycleLabels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/managed-by": "paas-engine", lifecyclePrefix + "installation-id": "INSTALLATION_ID",
	}
}

func lifecycleAnnotations(options Options) map[string]string {
	return map[string]string{
		lifecyclePrefix + "package-schema": "1", lifecyclePrefix + "release-version": options.Version,
		lifecyclePrefix + "source-revision": options.SourceRevision,
	}
}

func applyMarkers(meta map[string]any, options Options) {
	for group, markers := range map[string]map[string]string{"labels": lifecycleLabels(), "annotations": lifecycleAnnotations(options)} {
		values := asMap(meta[group])
		if values == nil {
			values = map[string]any{}
			meta[group] = values
		}
		for key, value := range markers {
			values[key] = value
		}
	}
}

func validateMarkers(meta map[string]any, options Options, complete bool) error {
	if meta == nil {
		return errors.New("resource metadata is required")
	}
	for _, key := range []string{"uid", "resourceVersion", "generation", "creationTimestamp", "deletionTimestamp", "deletionGracePeriodSeconds", "managedFields", "selfLink", "generateName"} {
		if _, exists := meta[key]; exists {
			return errors.New("live or generated resource metadata is not allowed")
		}
	}
	for group, markers := range map[string]map[string]string{"labels": lifecycleLabels(), "annotations": lifecycleAnnotations(options)} {
		values := asMap(meta[group])
		if raw, exists := meta[group]; exists && (raw == nil || values == nil) {
			return errors.New("metadata labels and annotations must be string maps")
		}
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return errors.New("metadata labels and annotations must be string maps")
			}
		}
		for key, expected := range markers {
			if value, exists := values[key]; exists && value != expected {
				return errors.New("conflicting lifecycle marker")
			} else if complete && !exists {
				return errors.New("required lifecycle marker is missing")
			}
		}
	}
	return nil
}

func validateResources(items []map[string]any, options Options, complete bool) (map[string]any, map[string]any, error) {
	catalogue := map[string]resourceEntry{}
	for _, entry := range resourceCatalogue() {
		if entry.Origin == "manifest" {
			catalogue[resourceKey(entry.APIVersion, entry.Kind, entry.Namespace, entry.Name)] = entry
		}
	}
	if len(items) != len(catalogue) {
		return nil, nil, errors.New("canonical HTTPS inventory must contain exactly the manifest-origin catalogue")
	}
	byID := map[string]map[string]any{}
	var config map[string]any
	for _, item := range items {
		meta := asMap(item["metadata"])
		key := resourceKey(text(item["apiVersion"]), text(item["kind"]), text(meta["namespace"]), text(meta["name"]))
		entry, known := catalogue[key]
		if !known || byID[entry.ID] != nil || item["apiVersion"] != entry.APIVersion ||
			item["kind"] != entry.Kind || meta["name"] != entry.Name {
			return nil, nil, errors.New("unknown, duplicate or misidentified canonical resource")
		}
		if namespace, exists := meta["namespace"]; exists && namespace != entry.Namespace {
			return nil, nil, errors.New("resource namespace does not match the catalogue")
		}
		if _, exists := item["status"]; exists {
			return nil, nil, errors.New("live resource status is not allowed")
		}
		if entry.Kind == "ClusterRole" {
			// Aggregation can replace explicit rules with dynamically selected
			// grants, which cannot satisfy this bounded permission profile.
			if _, exists := item["aggregationRule"]; exists {
				return nil, nil, errors.New("canonical ClusterRoles must not use permission aggregation")
			}
		}
		if err := validateMarkers(meta, options, complete); err != nil {
			return nil, nil, err
		}
		if asMap(meta["labels"])["app.kubernetes.io/managed-by"] != "paas-engine" ||
			asMap(meta["labels"])[lifecyclePrefix+"install-stage"] != entry.Stage {
			return nil, nil, errors.New("canonical managed-by and install-stage labels must match the catalogue")
		}
		if err := validatePlaceholders(item, "", item); err != nil {
			return nil, nil, err
		}
		if entry.Kind == "Job" || entry.Kind == "Deployment" {
			settings, err := validateWorkload(item, entry, options, complete)
			if err != nil {
				return nil, nil, err
			}
			if config != nil && !jsonEqual(config, settings) {
				return nil, nil, errors.New("bootstrap and runtime network configuration must be identical")
			}
			config = settings
		}
		byID[entry.ID] = item
	}
	if err := validatePermissions(byID, text(config["ingressClass"])); err != nil {
		return nil, nil, err
	}
	crd := byID["application-crd"]
	spec := asMap(crd["spec"])
	names := asMap(spec["names"])
	versions, ok := spec["versions"].([]any)
	if spec["group"] != "paas.mhmirzaei.ir" || spec["scope"] != "Namespaced" ||
		names["kind"] != "Application" || names["plural"] != "applications" || !ok || len(versions) == 0 {
		return nil, nil, errors.New("Application CRD specification is missing or inconsistent")
	}
	return config, crd, nil
}

func workloadContainer(item map[string]any) map[string]any {
	template := asMap(asMap(item["spec"])["template"])
	containers, _ := asMap(template["spec"])["containers"].([]any)
	if len(containers) != 1 {
		return nil
	}
	return asMap(containers[0])
}

func validateWorkload(item map[string]any, entry resourceEntry, options Options, complete bool) (map[string]any, error) {
	template := asMap(asMap(item["spec"])["template"])
	if err := validateMarkers(asMap(template["metadata"]), options, complete); err != nil {
		return nil, err
	}
	pod := asMap(template["spec"])
	container := workloadContainer(item)
	if container == nil || container["image"] != options.Image || pod["serviceAccountName"] != entry.Name {
		return nil, errors.New("workload must have one operator container with the expected image and account")
	}
	if _, exists := pod["initContainers"]; exists {
		return nil, errors.New("unexpected init containers in canonical workload")
	}
	if _, exists := pod["ephemeralContainers"]; exists {
		return nil, errors.New("unexpected ephemeral containers in canonical workload")
	}
	if complete && container["imagePullPolicy"] != "IfNotPresent" {
		return nil, errors.New("packaged workloads must use IfNotPresent")
	}
	args, ok := container["args"].([]any)
	if !ok {
		return nil, errors.New("workload arguments must be an array")
	}
	if entry.Kind == "Job" && (len(args) == 0 || args[0] != "bootstrap") {
		return nil, errors.New("canonical Job must invoke bootstrap")
	}
	settings, err := parseNetworkArguments(args)
	if err != nil {
		return nil, err
	}
	if entry.Kind == "Job" {
		seen := map[string]bool{}
		fixed := identityEnvironment(options)
		raw, exists := container["env"]
		env, ok := raw.([]any)
		if exists && !ok {
			return nil, errors.New("bootstrap environment must be an array")
		}
		for _, value := range env {
			field := asMap(value)
			name := text(field["name"])
			if field == nil || name == "" {
				return nil, errors.New("bootstrap environment entries must be named objects")
			}
			if expected, fixed := fixed[name]; fixed {
				if seen[name] || len(field) != 2 || field["value"] != expected {
					return nil, errors.New("conflicting or duplicate bootstrap identity environment binding")
				}
				seen[name] = true
			}
		}
		if complete && len(seen) != 3 {
			return nil, errors.New("bootstrap identity environment bindings are required")
		}
	}
	return settings, nil
}

var traefikIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

func parseNetworkArguments(args []any) (map[string]any, error) {
	bindings := map[string]string{
		"--network-mode": "networkMode", "--ingress-class": "ingressClass",
		"--traefik-http-entrypoint":      "traefikHttpEntrypoint",
		"--traefik-https-entrypoint":     "traefikHttpsEntrypoint",
		"--traefik-certificate-resolver": "traefikCertificateResolver",
	}
	result := map[string]any{}
	scope := false
	for i := 0; i < len(args); i++ {
		arg, ok := args[i].(string)
		if !ok {
			return nil, errors.New("workload arguments must be strings")
		}
		flag, value, equal := strings.Cut(arg, "=")
		if flag == "--namespaces" || flag == "--namespace" {
			return nil, errors.New("fixed namespace scope is not permitted")
		}
		if flag == "--all-namespaces" {
			if scope || (equal && value != "true") {
				return nil, errors.New("invalid or duplicate all-namespace scope")
			}
			scope = true
			continue
		}
		key, bound := bindings[flag]
		if !bound {
			if strings.HasPrefix(flag, "--traefik-") || strings.HasPrefix(flag, "--network-mode") || strings.HasPrefix(flag, "--ingress-class") {
				return nil, errors.New("unrecognized network flag")
			}
			continue
		}
		if _, exists := result[key]; exists {
			return nil, errors.New("duplicate network flag")
		}
		if !equal {
			i++
			if i >= len(args) {
				return nil, errors.New("network flag is missing its value")
			}
			value, ok = args[i].(string)
			if !ok || strings.HasPrefix(value, "--") {
				return nil, errors.New("malformed network flag value")
			}
		}
		result[key] = value
	}
	if !scope || len(result) != 5 || result["networkMode"] != "traefik-https" {
		return nil, errors.New("canonical workloads require explicit all-namespace scope and all five HTTPS settings")
	}
	if len(validation.IsDNS1123Subdomain(text(result["ingressClass"]))) != 0 {
		return nil, errors.New("IngressClass must be a valid Kubernetes resource name")
	}
	for _, key := range []string{"traefikHttpEntrypoint", "traefikHttpsEntrypoint", "traefikCertificateResolver"} {
		if !traefikIdentifier.MatchString(text(result[key])) {
			return nil, errors.New("Traefik identifiers must be 1..63 ASCII identifier characters")
		}
	}
	if result["traefikHttpEntrypoint"] == result["traefikHttpsEntrypoint"] {
		return nil, errors.New("Traefik HTTP and HTTPS entrypoints must differ")
	}
	return result, nil
}

func validatePlaceholders(value any, path string, item map[string]any) error {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if strings.Contains(key, "INSTALLATION_ID") || hasTemplateSyntax(key) {
				return errors.New("unrecognized template key")
			}
			// Escape field separators so a malicious key containing slashes
			// cannot masquerade as a fixed nested binding.
			field := strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
			if err := validatePlaceholders(child, path+"/"+field, item); err != nil {
				return err
			}
		}
	case []any:
		for i, child := range v {
			if err := validatePlaceholders(child, fmt.Sprintf("%s/%d", path, i), item); err != nil {
				return err
			}
		}
	case string:
		if hasTemplateSyntax(v) {
			return errors.New("unrecognized template placeholder")
		}
		if strings.Contains(v, "INSTALLATION_ID") {
			allowed := (path == "/metadata/labels/paas.mhmirzaei.ir~1installation-id" ||
				path == "/spec/template/metadata/labels/paas.mhmirzaei.ir~1installation-id") && v == "INSTALLATION_ID"
			if item["kind"] == "Job" {
				env, _ := workloadContainer(item)["env"].([]any)
				for i, field := range env {
					prefix := fmt.Sprintf("/spec/template/spec/containers/0/env/%d", i)
					if asMap(field)["name"] == "PAAS_INSTALLATION_ID" {
						allowed = allowed || (path == prefix+"/name" && v == "PAAS_INSTALLATION_ID") ||
							(path == prefix+"/value" && v == "INSTALLATION_ID")
					}
				}
			}
			if !allowed {
				return errors.New("installation sentinel occurs outside a fixed binding")
			}
		}
	}
	return nil
}

func hasTemplateSyntax(value string) bool {
	return strings.Contains(value, "{{") || strings.Contains(value, "}}") ||
		strings.Contains(value, "${") || strings.Contains(value, "$(")
}

func permissionRule(group string, resources, verbs []string) map[string]any {
	return map[string]any{"apiGroups": []string{group}, "resources": resources, "verbs": verbs}
}

func validatePermissions(byID map[string]map[string]any, ingressClass string) error {
	selected := permissionRule("networking.k8s.io", []string{"ingressclasses"}, []string{"get"})
	selected["resourceNames"] = []string{ingressClass}
	read := []string{"get", "list", "watch"}
	write := []string{"get", "list", "watch", "create", "patch", "update", "delete"}
	profiles := map[string][]map[string]any{
		"ingressclass-role":      {selected},
		"bootstrap-cluster-role": {permissionRule("admissionregistration.k8s.io", []string{"validatingwebhookconfigurations"}, []string{"get", "create", "patch", "update"})},
		"bootstrap-role":         {permissionRule("", []string{"secrets"}, []string{"get", "create", "patch", "update"})},
		"operator-role": {
			permissionRule("paas.mhmirzaei.ir", []string{"applications"}, read),
			permissionRule("paas.mhmirzaei.ir", []string{"applications/status", "applications/finalizers"}, []string{"get", "patch", "update"}),
			permissionRule("apps", []string{"deployments"}, write),
			permissionRule("", []string{"services", "configmaps", "secrets"}, write),
			permissionRule("networking.k8s.io", []string{"ingresses"}, write),
			permissionRule("traefik.io", []string{"middlewares"}, []string{"get", "list", "watch", "create", "patch", "delete"}),
		},
	}
	for id, expected := range profiles {
		actual, ok := byID[id]["rules"].([]any)
		if !ok || len(actual) != len(expected) {
			return errors.New("canonical role rules do not match the bounded permission profile")
		}
		seen := map[string]bool{}
		for _, rule := range actual {
			key, err := normalizedRule(asMap(rule))
			if err != nil || seen[key] {
				return errors.New("invalid or duplicate canonical permission rule")
			}
			seen[key] = true
		}
		for _, rule := range expected {
			// Decode fixed []string values into the same representation as input.
			normalized, _ := decodeJSONObject(jsonBytes(rule))
			key, _ := normalizedRule(normalized)
			if !seen[key] {
				return errors.New("canonical role grants missing or excessive permissions")
			}
		}
	}
	for _, binding := range []struct{ id, kind, role, account string }{
		{"bootstrap-cluster-binding", "ClusterRole", "operator-bootstrap", "operator-bootstrap"},
		{"bootstrap-binding", "Role", "operator-bootstrap", "operator-bootstrap"},
		{"operator-binding", "ClusterRole", "operator", "operator"},
		{"ingressclass-binding", "ClusterRole", "operator-ingress-class", "operator"},
	} {
		item := byID[binding.id]
		wantRef := map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": binding.kind, "name": binding.role}
		wantSubjects := []any{map[string]any{"kind": "ServiceAccount", "name": binding.account, "namespace": "paas-system"}}
		if !jsonEqual(item["roleRef"], wantRef) || !jsonEqual(item["subjects"], wantSubjects) {
			return errors.New("canonical role binding must reference the expected role and service account")
		}
	}
	return nil
}

func normalizedRule(rule map[string]any) (string, error) {
	if rule == nil || len(rule) < 3 || len(rule) > 4 {
		return "", errors.New("invalid permission rule")
	}
	normalized := map[string]any{}
	for key, raw := range rule {
		if key != "apiGroups" && key != "resources" && key != "verbs" && key != "resourceNames" {
			return "", errors.New("unexpected permission field")
		}
		values, ok := raw.([]any)
		if !ok || len(values) == 0 {
			return "", errors.New("invalid permission values")
		}
		set := map[string]bool{}
		var ordered []string
		for _, value := range values {
			name, ok := value.(string)
			if !ok || set[name] || strings.Contains(name, "*") {
				return "", errors.New("duplicate, wildcard or invalid permission value")
			}
			set[name] = true
			ordered = append(ordered, name)
		}
		sort.Strings(ordered)
		normalized[key] = ordered
	}
	return string(jsonBytes(normalized)), nil
}
