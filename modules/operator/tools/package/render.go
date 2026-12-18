package main

import (
	"bytes"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"errors"
	"io"
	"strings"

	"github.com/distribution/reference"
	"github.com/mirzawho/paas-engine/modules/operator/internal/networkconfig"
	"github.com/mirzawho/paas-engine/modules/operator/internal/operator"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

const stageLabel = "paas.mhmirzaei.ir/install-stage"

type Settings struct {
	Image                      string
	Namespaces                 []string
	AllNamespaces              bool
	IngressClass               string
	NetworkMode                string
	TraefikHTTPEntrypoint      string
	TraefikHTTPSEntrypoint     string
	TraefikCertificateResolver string
}

func Render(input []byte, settings Settings) ([]byte, error) {
	if _, err := reference.ParseNormalizedNamed(settings.Image); err != nil {
		return nil, errors.New("image must be a valid Docker image reference")
	}
	for _, name := range settings.Namespaces {
		if strings.Contains(name, ",") {
			return nil, errors.New("namespace entries must each identify one namespace")
		}
	}
	if settings.AllNamespaces && settings.Namespaces != nil {
		return nil, errors.New("all-namespaces and explicit namespace settings are mutually exclusive")
	}
	scope := "--namespaces=" + strings.Join(settings.Namespaces, ",")
	if settings.AllNamespaces {
		scope = "--all-namespaces"
	}
	config, err := operator.ParseConfig([]string{scope, "--ingress-class=" + settings.IngressClass})
	if err != nil {
		return nil, errors.New("valid explicit namespace scope and ingress class are required")
	}
	network, err := networkconfig.Normalize(networkconfig.Settings{Mode: settings.NetworkMode, HTTPEntrypoint: settings.TraefikHTTPEntrypoint, HTTPSEntrypoint: settings.TraefikHTTPSEntrypoint, CertificateResolver: settings.TraefikCertificateResolver})
	if err != nil {
		return nil, err
	}
	type resourceID struct{ apiVersion, kind, namespace, name string }
	required := map[resourceID]bool{
		{"apiextensions.k8s.io/v1", "CustomResourceDefinition", "", "applications.paas.mhmirzaei.ir"}: false,
		{"v1", "ServiceAccount", "paas-system", "operator"}:                                           false,
		{"v1", "ServiceAccount", "paas-system", "operator-bootstrap"}:                                 false,
		{"v1", "Service", "paas-system", "operator-webhook"}:                                          false,
		{"rbac.authorization.k8s.io/v1", "ClusterRole", "", "operator-bootstrap"}:                     false,
		{"rbac.authorization.k8s.io/v1", "ClusterRoleBinding", "", "operator-bootstrap"}:              false,
		{"rbac.authorization.k8s.io/v1", "Role", "paas-system", "operator-bootstrap"}:                 false,
		{"rbac.authorization.k8s.io/v1", "RoleBinding", "paas-system", "operator-bootstrap"}:          false,
		{"rbac.authorization.k8s.io/v1", "Role", "phase1-acceptance", "operator"}:                     false,
		{"rbac.authorization.k8s.io/v1", "RoleBinding", "phase1-acceptance", "operator"}:              false,
		{"batch/v1", "Job", "paas-system", "operator-bootstrap"}:                                      false,
		{"apps/v1", "Deployment", "paas-system", "operator"}:                                          false,
	}
	decoder := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(input), 4096)
	var output bytes.Buffer
	for {
		var content map[string]any
		if err := decoder.Decode(&content); err == io.EOF {
			break
		} else if err != nil {
			return nil, errors.New("installation input must be valid Kubernetes YAML objects")
		}
		if len(content) == 0 {
			continue
		}
		object := &unstructured.Unstructured{Object: content}
		id := resourceID{object.GetAPIVersion(), object.GetKind(), object.GetNamespace(), object.GetName()}
		seen, expected := required[id]
		stage := object.GetLabels()[stageLabel]
		if !expected || seen || (stage != "bootstrap" && stage != "runtime") {
			return nil, errors.New("installation input contains an unexpected, duplicate, or unstaged resource")
		}
		required[id] = true
		if object.GetKind() == "Deployment" || object.GetKind() == "Job" {
			if err := configureWorkload(object, settings.Image, config, network); err != nil {
				return nil, err
			}
		}
		objects := []*unstructured.Unstructured{object}
		if (object.GetKind() == "Role" || object.GetKind() == "RoleBinding") && object.GetName() == "operator" {
			if stage != "runtime" {
				return nil, errors.New("runtime permissions must belong to the runtime installation stage")
			}
			if object.GetKind() == "Role" {
				rules, found, err := unstructured.NestedSlice(object.Object, "rules")
				if err != nil || !found {
					return nil, errors.New("runtime Role rules are missing or malformed")
				}
				hasMiddleware := false
				for _, raw := range rules {
					rule, ok := raw.(map[string]any)
					if !ok {
						return nil, errors.New("runtime Role rule is malformed")
					}
					for _, group := range valueSlice(rule["apiGroups"]) {
						for _, resource := range valueSlice(rule["resources"]) {
							if group == "traefik.io" && resource == "middlewares" {
								hasMiddleware = true
							}
						}
					}
				}
				if !hasMiddleware {
					rules = append(rules, map[string]any{"apiGroups": []any{"traefik.io"}, "resources": []any{"middlewares"}, "verbs": []any{"get", "list", "watch", "create", "patch", "delete"}})
					if err := unstructured.SetNestedSlice(object.Object, rules, "rules"); err != nil {
						return nil, errors.New("runtime Role rules could not be configured")
					}
				}
			}
			if config.AllNamespaces {
				object.SetKind("Cluster" + object.GetKind())
				object.SetNamespace("")
				if object.GetKind() == "ClusterRoleBinding" {
					if err := unstructured.SetNestedField(object.Object, "ClusterRole", "roleRef", "kind"); err != nil {
						return nil, errors.New("runtime binding could not be configured")
					}
				}
			} else {
				objects = nil
				for _, namespace := range config.Namespaces {
					clone := object.DeepCopy()
					clone.SetNamespace(namespace)
					objects = append(objects, clone)
				}
			}
		}
		for _, item := range objects {
			encoded, err := yaml.Marshal(item.Object)
			if err != nil {
				return nil, errors.New("installation resource could not be encoded")
			}
			output.WriteString("---\n")
			output.Write(encoded)
		}
	}
	for _, seen := range required {
		if !seen {
			return nil, errors.New("installation input is missing a required package resource")
		}
	}
	if network.Mode == networkconfig.HTTPS {
		for _, object := range []map[string]any{
			{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole", "metadata": map[string]any{"name": "operator-ingress-class", "labels": map[string]any{stageLabel: "runtime"}}, "rules": []any{map[string]any{"apiGroups": []any{"networking.k8s.io"}, "resources": []any{"ingressclasses"}, "resourceNames": []any{config.IngressClassName}, "verbs": []any{"get"}}}},
			{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRoleBinding", "metadata": map[string]any{"name": "operator-ingress-class", "labels": map[string]any{stageLabel: "runtime"}}, "roleRef": map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "operator-ingress-class"}, "subjects": []any{map[string]any{"kind": "ServiceAccount", "name": "operator", "namespace": "paas-system"}}},
		} {
			encoded, err := yaml.Marshal(object)
			if err != nil {
				return nil, errors.New("installation resource could not be encoded")
			}
			output.WriteString("---\n")
			output.Write(encoded)
		}
	}
	return output.Bytes(), nil
}

func valueSlice(value any) []any {
	values, _ := value.([]any)
	return values
}

func configureWorkload(object *unstructured.Unstructured, image string, config operator.Config, network networkconfig.Settings) error {
	containers, found, err := unstructured.NestedSlice(object.Object, "spec", "template", "spec", "containers")
	if err != nil || !found || len(containers) != 1 {
		return errors.New("installation workload must contain exactly one Operator container")
	}
	container, ok := containers[0].(map[string]any)
	if !ok {
		return errors.New("installation workload container is malformed")
	}
	args, ok := container["args"].([]any)
	if !ok {
		return errors.New("installation workload arguments are missing or malformed")
	}
	var updated []any
	for i := 0; i < len(args); i++ {
		arg, ok := args[i].(string)
		if !ok {
			return errors.New("installation workload arguments must be strings")
		}
		if arg == "--namespaces" || arg == "--ingress-class" || arg == "--network-mode" || arg == "--traefik-http-entrypoint" || arg == "--traefik-https-entrypoint" || arg == "--traefik-certificate-resolver" {
			i++
			if i >= len(args) {
				return errors.New("installation workload setting has no value")
			}
			value, ok := args[i].(string)
			if !ok || value == "" || strings.HasPrefix(value, "--") {
				return errors.New("installation workload setting has an invalid value")
			}
			continue
		}
		if arg != "--all-namespaces" && !strings.HasPrefix(arg, "--all-namespaces=") && !strings.HasPrefix(arg, "--namespaces=") && !strings.HasPrefix(arg, "--ingress-class=") && !strings.HasPrefix(arg, "--network-mode=") && !strings.HasPrefix(arg, "--traefik-http-entrypoint=") && !strings.HasPrefix(arg, "--traefik-https-entrypoint=") && !strings.HasPrefix(arg, "--traefik-certificate-resolver=") {
			updated = append(updated, arg)
		}
	}
	scope := "--namespaces=" + strings.Join(config.Namespaces, ",")
	if config.AllNamespaces {
		scope = "--all-namespaces"
	}
	container["args"] = append(updated, scope, "--ingress-class="+config.IngressClassName, "--network-mode="+network.Mode, "--traefik-http-entrypoint="+network.HTTPEntrypoint, "--traefik-https-entrypoint="+network.HTTPSEntrypoint, "--traefik-certificate-resolver="+network.CertificateResolver)
	container["image"], container["imagePullPolicy"] = image, "Never"
	if err := unstructured.SetNestedSlice(object.Object, containers, "spec", "template", "spec", "containers"); err != nil {
		return errors.New("installation workload could not be configured")
	}
	return nil
}
