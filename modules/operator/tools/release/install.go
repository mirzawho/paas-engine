package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"
)

const stageLabel = "paas.mhmirzaei.ir/install-stage"

func mapping(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func nested(object map[string]any, keys ...string) any {
	var value any = object
	for _, key := range keys {
		value = mapping(value)[key]
	}
	return value
}

type resourceID struct{ api, kind, namespace, name string }

type namespaceScope string

const (
	scopeAll        namespaceScope = "all"
	scopeRestricted namespaceScope = "restricted"
)

func validateInstall(filename, image string) error {
	_, err := validatedInstallScope(filename, image)
	return err
}

// Scope is returned only after the entire manifest matches a supported contract.
// In particular, a flag or a single ClusterRole is not proof of cluster-wide scope.
func validatedInstallScope(filename, image string) (namespaceScope, error) {
	body, err := readSmall(filename, 8<<20)
	if err != nil {
		return "", err
	}
	for _, scope := range []namespaceScope{scopeAll, scopeRestricted} {
		if err := validateInstallForScope(body, image, scope); err == nil {
			return scope, nil
		}
	}
	return "", errors.New("installation does not match a supported coordinated namespace scope")
}

func validateInstallForScope(body []byte, image string, scope namespaceScope) error {
	required := map[resourceID]string{}
	add := func(api, kind, namespace, name, stage string) {
		required[resourceID{api, kind, namespace, name}] = stage
	}
	add("apiextensions.k8s.io/v1", "CustomResourceDefinition", "", "applications.paas.mhmirzaei.ir", "runtime")
	for _, name := range []string{"operator", "operator-bootstrap"} {
		stage := "runtime"
		if name == "operator-bootstrap" {
			stage = "bootstrap"
		}
		add("v1", "ServiceAccount", "paas-system", name, stage)
	}
	add("v1", "Service", "paas-system", "operator-webhook", "runtime")
	for _, kind := range []string{"ClusterRole", "ClusterRoleBinding"} {
		add("rbac.authorization.k8s.io/v1", kind, "", "operator-bootstrap", "bootstrap")
	}
	for _, kind := range []string{"Role", "RoleBinding"} {
		add("rbac.authorization.k8s.io/v1", kind, "paas-system", "operator-bootstrap", "bootstrap")
		if scope == scopeAll {
			add("rbac.authorization.k8s.io/v1", "Cluster"+kind, "", "operator", "runtime")
		} else {
			for _, ns := range strings.Split(namespaces, ",") {
				add("rbac.authorization.k8s.io/v1", kind, ns, "operator", "runtime")
			}
		}
	}
	add("batch/v1", "Job", "paas-system", "operator-bootstrap", "bootstrap")
	add("apps/v1", "Deployment", "paas-system", "operator", "runtime")
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	for {
		var object map[string]any
		err := decoder.Decode(&object)
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("installation must contain valid Kubernetes YAML")
		}
		if len(object) == 0 {
			continue
		}
		meta := mapping(object["metadata"])
		text := func(v any) string { s, _ := v.(string); return s }
		id := resourceID{text(object["apiVersion"]), text(object["kind"]), text(meta["namespace"]), text(meta["name"])}
		stage, exists := required[id]
		if !exists || nested(meta, "labels", stageLabel) != stage {
			return errors.New("installation contains unexpected, duplicate, incorrectly staged, or out-of-scope resources")
		}
		delete(required, id)
		valid := true
		switch id.kind {
		case "CustomResourceDefinition":
			valid = validCRD(object)
		case "Job", "Deployment":
			valid = validWorkload(object, image, id.kind == "Job", scope)
		case "Service":
			ports, _ := nested(object, "spec", "ports").([]any)
			valid = nested(object, "spec", "type") == "ClusterIP" &&
				reflect.DeepEqual(nested(object, "spec", "selector"), map[string]any{"app.kubernetes.io/name": "paas-engine-operator"}) &&
				len(ports) == 1 && mapping(ports[0])["port"] == 443 && mapping(ports[0])["targetPort"] == "webhook" &&
				mapping(ports[0])["protocol"] == "TCP"
		case "RoleBinding", "ClusterRoleBinding":
			kind := strings.TrimSuffix(id.kind, "Binding")
			subjects, _ := object["subjects"].([]any)
			valid = reflect.DeepEqual(object["roleRef"], map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": kind, "name": id.name}) &&
				len(subjects) == 1 && reflect.DeepEqual(subjects[0], map[string]any{"kind": "ServiceAccount", "name": id.name, "namespace": "paas-system"})
		case "Role", "ClusterRole":
			valid = validRules(object, id, scope)
		}
		if !valid {
			return fmt.Errorf("installation %s does not match the coordinated package contract", id.kind)
		}
	}
	if len(required) != 0 {
		return errors.New("installation is missing required staged resources or namespace permissions")
	}
	return nil
}

func validCRD(object map[string]any) bool {
	if nested(object, "spec", "group") != "paas.mhmirzaei.ir" || nested(object, "spec", "scope") != "Namespaced" ||
		nested(object, "spec", "names", "kind") != "Application" || nested(object, "spec", "names", "plural") != "applications" {
		return false
	}
	versions, _ := nested(object, "spec", "versions").([]any)
	if len(versions) != 1 {
		return false
	}
	version := mapping(versions[0])
	schema := mapping(nested(version, "schema", "openAPIV3Schema"))
	return version["name"] == "v1alpha1" && version["served"] == true && version["storage"] == true &&
		schema["type"] == "object" && len(mapping(nested(schema, "properties", "spec"))) > 0 &&
		len(mapping(nested(schema, "properties", "status"))) > 0 &&
		nested(version, "subresources", "status") != nil
}

func validWorkload(object map[string]any, image string, bootstrap bool, scope namespaceScope) bool {
	pod := mapping(nested(object, "spec", "template", "spec"))
	account, containerName := "operator", "operator"
	if bootstrap {
		account, containerName = "operator-bootstrap", "bootstrap"
	}
	containers, _ := pod["containers"].([]any)
	if pod["serviceAccountName"] != account || len(containers) != 1 || lenSlice(pod["initContainers"]) != 0 {
		return false
	}
	container := mapping(containers[0])
	if container["name"] != containerName || container["image"] != image || container["imagePullPolicy"] != "Never" ||
		lenSlice(container["command"]) != 0 || lenSlice(container["env"]) != 0 || lenSlice(container["envFrom"]) != 0 {
		return false
	}
	arguments, _ := container["args"].([]any)
	expected := map[string]bool{"--namespaces=" + namespaces: true, "--ingress-class=traefik": true}
	if scope == scopeAll {
		delete(expected, "--namespaces="+namespaces)
		expected["--all-namespaces"] = true
		expected["--network-mode=http"] = true
		expected["--traefik-http-entrypoint=web"] = true
		expected["--traefik-https-entrypoint=websecure"] = true
		expected["--traefik-certificate-resolver=letsencrypt"] = true
	}
	if bootstrap {
		expected["--bootstrap-only"] = true
		if pod["restartPolicy"] != "OnFailure" {
			return false
		}
	} else {
		for _, arg := range []string{"--cert-dir=/tmp/k8s-webhook-server/serving-certs", "--webhook-port=9443", "--health-address=:8081"} {
			expected[arg] = true
		}
		// The Service's named target must resolve to the fixed admission
		// listener, not merely to a container with the correct image/args.
		ports, _ := container["ports"].([]any)
		webhookPorts := 0
		for _, raw := range ports {
			port := mapping(raw)
			if port["name"] == "webhook" {
				webhookPorts++
				if port["containerPort"] != 9443 || port["protocol"] != "TCP" {
					return false
				}
			}
		}
		if webhookPorts != 1 {
			return false
		}
		if nested(object, "spec", "replicas") != 1 ||
			!reflect.DeepEqual(nested(object, "spec", "selector", "matchLabels"), map[string]any{"app.kubernetes.io/name": "paas-engine-operator"}) ||
			nested(object, "spec", "template", "metadata", "labels", "app.kubernetes.io/name") != "paas-engine-operator" {
			return false
		}
		volumes, _ := pod["volumes"].([]any)
		mounts, _ := container["volumeMounts"].([]any)
		if len(volumes) != 1 || mapping(volumes[0])["name"] != "webhook-tls" ||
			nested(mapping(volumes[0]), "secret", "secretName") != "operator-webhook-tls" ||
			len(mounts) != 1 || mapping(mounts[0])["name"] != "webhook-tls" ||
			mapping(mounts[0])["mountPath"] != "/tmp/k8s-webhook-server/serving-certs" || mapping(mounts[0])["readOnly"] != true {
			return false
		}
	}
	for _, argument := range arguments {
		value, ok := argument.(string)
		if scope == scopeAll && value == "--all-namespaces=true" {
			value = "--all-namespaces"
		}
		if !ok || !expected[value] {
			return false
		}
		delete(expected, value)
	}
	return len(expected) == 0
}

func lenSlice(value any) int {
	list, _ := value.([]any)
	return len(list)
}

// Compare expanded permissions, not rule order/grouping. This checks both the
// runtime rights in either supported scope and the limited bootstrap grants.
func validRules(object map[string]any, id resourceID, scope namespaceScope) bool {
	if object["aggregationRule"] != nil {
		return false
	}
	expected := map[string]bool{}
	grant := func(group, resources, verbs, names string) {
		for _, resource := range strings.Split(resources, ",") {
			for _, verb := range strings.Split(verbs, ",") {
				expected[group+"|"+resource+"|"+verb+"|"+names] = true
			}
		}
	}
	if id.kind == "ClusterRole" && id.name == "operator-bootstrap" {
		grant("", "namespaces", "get,create", "")
		grant("admissionregistration.k8s.io", "validatingwebhookconfigurations", "create", "")
		grant("admissionregistration.k8s.io", "validatingwebhookconfigurations", "get,update,patch", "operator-validating-webhook")
	} else if id.name == "operator-bootstrap" {
		grant("", "secrets", "create", "")
		grant("", "secrets", "get,patch", "operator-webhook-tls")
	} else {
		grant("", "configmaps,secrets,services", "create,delete,get,list,patch,watch", "")
		grant("", "pods", "get,list,watch", "")
		grant("apps", "deployments", "create,get,list,patch,watch", "")
		grant("apps", "replicasets", "get,list,watch", "")
		grant("networking.k8s.io", "ingresses", "create,delete,get,list,patch,watch", "")
		grant("paas.mhmirzaei.ir", "applications", "get,list,watch", "")
		grant("paas.mhmirzaei.ir", "applications/status", "get,patch,update", "")
		if scope == scopeAll {
			grant("traefik.io", "middlewares", "create,delete,get,list,patch,watch", "")
		}
	}
	actual := map[string]bool{}
	rules, _ := object["rules"].([]any)
	for _, raw := range rules {
		rule := mapping(raw)
		for key := range rule {
			if key != "apiGroups" && key != "resources" && key != "verbs" && key != "resourceNames" {
				return false
			}
		}
		names := ""
		if values, ok := rule["resourceNames"].([]any); ok {
			if len(values) != 1 {
				return false
			}
			names, ok = values[0].(string)
			if !ok {
				return false
			}
		}
		groups, _ := rule["apiGroups"].([]any)
		resources, _ := rule["resources"].([]any)
		verbs, _ := rule["verbs"].([]any)
		for _, group := range groups {
			for _, resource := range resources {
				for _, verb := range verbs {
					actual[fmt.Sprint(group)+"|"+fmt.Sprint(resource)+"|"+fmt.Sprint(verb)+"|"+names] = true
				}
			}
		}
	}
	return reflect.DeepEqual(actual, expected)
}
