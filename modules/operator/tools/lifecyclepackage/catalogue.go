package main

import (
	"errors"
	"regexp"
	"sort"
	"strings"
)

const lifecyclePrefix = "paas.mhmirzaei.ir/"

type resourceEntry struct {
	ID         string `json:"id"`
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Stage      string `json:"stage"`
	Origin     string `json:"origin"`
	Condition  string `json:"condition"`
	Retain     bool   `json:"retain"`
}

// This bounded profile is provisional: operator ClusterRole/Binding identities
// and --all-namespaces await comparison with accepted #34 rendered sources.
func resourceCatalogue() []resourceEntry {
	const rbac = "rbac.authorization.k8s.io/v1"
	entries := []resourceEntry{
		{"application-crd", "apiextensions.k8s.io/v1", "CustomResourceDefinition", "", "applications.paas.mhmirzaei.ir", "runtime", "manifest", "always", true},
		{"bootstrap-account", "v1", "ServiceAccount", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-cluster-role", rbac, "ClusterRole", "", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-cluster-binding", rbac, "ClusterRoleBinding", "", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-role", rbac, "Role", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-binding", rbac, "RoleBinding", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"bootstrap-job", "batch/v1", "Job", "paas-system", "operator-bootstrap", "bootstrap", "manifest", "always", false},
		{"operator-account", "v1", "ServiceAccount", "paas-system", "operator", "runtime", "manifest", "always", false},
		{"operator-role", rbac, "ClusterRole", "", "operator", "runtime", "manifest", "always", false},
		{"operator-binding", rbac, "ClusterRoleBinding", "", "operator", "runtime", "manifest", "always", false},
		{"operator-service", "v1", "Service", "paas-system", "operator-webhook", "runtime", "manifest", "always", false},
		{"operator-deployment", "apps/v1", "Deployment", "paas-system", "operator", "runtime", "manifest", "always", false},
		{"ingressclass-role", rbac, "ClusterRole", "", "operator-ingress-class", "runtime", "manifest", "traefik-https", false},
		{"ingressclass-binding", rbac, "ClusterRoleBinding", "", "operator-ingress-class", "runtime", "manifest", "traefik-https", false},
		{"admission-secret", "v1", "Secret", "paas-system", "operator-webhook-tls", "bootstrap", "bootstrap", "always", false},
		{"admission-webhook", "admissionregistration.k8s.io/v1", "ValidatingWebhookConfiguration", "", "operator-validating-webhook", "bootstrap", "bootstrap", "always", false},
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries
}

var fullSource = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var immutableDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// OCI/Docker repository path components are lowercase and cannot contain tags.
const repositoryComponent = `[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*`

var ghcrRepository = regexp.MustCompile(`^ghcr[.]io/` + repositoryComponent + `(?:/` + repositoryComponent + `)*$`)

func validateOptions(options Options) error {
	if !((options.Version == "operator-v0.2.0" && options.UpgradeFrom == "none") ||
		(options.Version == "operator-v0.2.1" && options.UpgradeFrom == "operator-v0.2.0")) {
		return errors.New("unsupported release version or predecessor")
	}
	if !fullSource.MatchString(options.SourceRevision) || options.Platform != "linux/arm64" || options.KubernetesMinor != "1.37" {
		return errors.New("explicit full lowercase source revision, linux/arm64 and Kubernetes 1.37 are required")
	}
	repository, digest, found := strings.Cut(options.Image, "@")
	if !found || len(repository) > 255 || !ghcrRepository.MatchString(repository) || !immutableDigest.MatchString(digest) {
		return errors.New("image must be a qualified untagged ghcr.io repository at a lowercase SHA256 digest")
	}
	return nil
}

func asMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func resourceKey(apiVersion, kind, namespace, name string) string {
	return apiVersion + "/" + kind + "/" + namespace + "/" + name
}

func text(value any) string {
	result, _ := value.(string)
	return result
}
