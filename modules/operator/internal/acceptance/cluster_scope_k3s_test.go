//go:build integration && k3s

package acceptance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	scopeBefore      = "operator-scope-before"
	scopeAfter       = "operator-scope-after"
	scopeTerminating = "operator-scope-terminating"
	scopeEmpty       = "operator-scope-empty"
	scopeSystem      = "paas-system"
	scopeStage       = "paas.mhmirzaei.ir/install-stage"
	scopeWait        = 3 * time.Minute
)

// This is deliberately a single ordered test, not parallel subtests. It installs
// a fresh package. Do not run it together with the older installed-target suites.
// All SCOPE_* inputs are mandatory; absence is a failure, never a passing skip.
// SCOPE_DESTRUCTIVE_CONSENT must equal "issue-34-test-owned-resources".
// SCOPE_INSTALL_YAML is the generated install.yaml, with sibling metadata.txt;
// SCOPE_INSTALL_SHA256 pins its unchanged bytes. SCOPE_SOURCE_REVISION is a full
// 40/64 lowercase hex source ID; SCOPE_OPERATOR_IMAGE and SCOPE_IMAGE_ID must
// match metadata.txt (image_reference/image_id); platform must be linux/arm64.
// SCOPE_KUBECONFIG and SCOPE_K3S_CONTEXT explicitly select a loopback-only local
// v1.37.1+k3s1 linux/arm64 target. Credentials must permit package installation,
// node reads and SubjectAccessReview, but no user binding is ever created.
// The owner must approve this exact target and destructive fresh installation.
func TestReconcileOrderedNamespaceFixturesUsingTheGeneratedClusterWidePackage(t *testing.T) {
	h, objects, image, imageID := newScopeHarness(t)
	// All conflicts, including bootstrap-generated fixed objects, are assessed
	// before the first write. Even managed-looking existing objects are foreign.
	h.preflightScope(t, objects)
	userBefore := h.scopeUserAccess(t)
	rbacBefore := h.scopeRBAC(t)
	var namespacesBefore corev1.NamespaceList
	if h.kube.List(h.ctx, &namespacesBefore) != nil {
		t.Fatal("namespace metadata baseline could not be observed; no fixture writes performed")
	}
	beforeNS := h.scopeNamespace(t, scopeBefore)
	unrelatedCM := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "scope-unrelated", Namespace: scopeBefore}, Data: map[string]string{"fixture": "unchanged"}}
	unrelatedSecret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "scope-unrelated", Namespace: scopeBefore}, Data: map[string][]byte{"fixture": []byte("synthetic-unchanged")}}
	h.scopeCreate(t, unrelatedCM)
	h.scopeCreate(t, unrelatedSecret)
	cmBefore, secretBefore := unrelatedCM.DeepCopy(), unrelatedSecret.DeepCopy()
	systemNS := h.scopeNamespace(t, scopeSystem)
	for _, object := range objects {
		if object.GetLabels()[scopeStage] == "bootstrap" {
			h.scopeCreate(t, object.DeepCopy())
		}
	}
	job, bootstrapPod := h.scopeBootstrap(t, image, imageID)
	h.scopeBootstrapOutputs(t, job)
	for _, object := range objects {
		if object.GetLabels()[scopeStage] == "runtime" {
			h.scopeCreate(t, object.DeepCopy())
		}
	}
	h.poll(t, "established Application CRD and fail-closed admission wiring", scopeWait, func() bool {
		var crd apiextensionsv1.CustomResourceDefinition
		var webhook admissionv1.ValidatingWebhookConfiguration
		if h.kube.Get(h.ctx, client.ObjectKey{Name: "applications.paas.mhmirzaei.ir"}, &crd) != nil ||
			h.kube.Get(h.ctx, client.ObjectKey{Name: "operator-validating-webhook"}, &webhook) != nil || len(webhook.Webhooks) != 1 {
			return false
		}
		w := webhook.Webhooks[0]
		if w.FailurePolicy == nil || *w.FailurePolicy != admissionv1.Fail || len(w.ClientConfig.CABundle) == 0 ||
			w.ClientConfig.Service == nil || w.ClientConfig.Service.Namespace != scopeSystem || w.ClientConfig.Service.Name != "operator-webhook" {
			return false
		}
		for _, c := range crd.Status.Conditions {
			if c.Type == apiextensionsv1.Established && c.Status == apiextensionsv1.ConditionTrue {
				return true
			}
		}
		return false
	})
	operatorBefore, operatorPod := h.scopeOperator(t, image, imageID)
	h.scopeRuntimeAccess(t)
	rolesBefore := h.scopeRBAC(t)
	scopeInstalledRBAC(t, rbacBefore, rolesBefore, objects)
	// A dry-run invalid submission must be rejected by the real admission
	// service (not just the CRD schema) before the first valid fixture.
	invalid := scopeApplication(scopeBefore, "scope-admission-probe")
	invalid.Spec.Domain = scopeString("scope.local") // domain requires port
	err := h.kube.Create(h.ctx, invalid, client.DryRunAll)
	if !apierrors.IsForbidden(err) && !apierrors.IsInvalid(err) {
		t.Fatal("admission did not reject the invalid dry-run fixture")
	}
	first := h.scopeApp(t, scopeApplication(scopeBefore, "scope-nginx"))
	firstExecution := h.ready(t, first, scopeWait)
	// AC-3: do not move this namespace creation above Operator readiness.
	afterNS := h.scopeNamespace(t, scopeAfter)
	second := h.scopeApp(t, scopeApplication(scopeAfter, "scope-nginx"))
	secondExecution := h.ready(t, second, scopeWait)
	if firstExecution.deployment.Namespace == secondExecution.deployment.Namespace || first.UID == second.UID {
		t.Fatal("same-name fixtures did not retain separate namespace identities")
	}
	secondSnapshot := h.scopeSnapshot(t, secondExecution)
	h.update(t, first, func(a *paasv1alpha1.Application) { a.Spec.Resources.Memory = "192Mi" })
	updated := h.ready(t, first, scopeWait)
	if updated.deployment.UID != firstExecution.deployment.UID || updated.pod.UID == firstExecution.pod.UID {
		t.Fatal("memory rollout did not preserve Deployment identity and replace the execution")
	}
	h.scopeUnchanged(t, secondSnapshot)
	deletedResources := h.scopeOwnedClosure(t, first)
	h.scopeDelete(t, first)
	h.poll(t, "owner garbage collection of deleted first Application and workload", scopeWait, func() bool {
		for _, object := range deletedResources {
			copy := object.DeepCopyObject().(client.Object)
			if !apierrors.IsNotFound(h.kube.Get(h.ctx, client.ObjectKeyFromObject(object), copy)) {
				return false
			}
		}
		return true
	})
	h.scopeUnchanged(t, secondSnapshot)
	h.scopeUnchanged(t, []client.Object{cmBefore, secretBefore})
	h.scopeEnvironment(t, second)
	h.scopeConflict(t, scopeAfter)
	emptyNS := h.scopeNamespace(t, scopeEmpty)
	// Exercise an actual terminating namespace, held by a test-owned object
	// finalizer. No namespace /finalize operation or foreign finalizer removal.
	terminatingNS := h.scopeNamespace(t, scopeTerminating)
	hold := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "scope-hold", Namespace: scopeTerminating, Finalizers: []string{"acceptance.paas.mhmirzaei.ir/hold"}}}
	h.scopeCreate(t, hold)
	holdUID := hold.UID
	t.Cleanup(func() { h.scopeReleaseHold(t, hold, holdUID) })
	dying := h.scopeApp(t, scopeApplication(scopeTerminating, "scope-nginx"))
	h.ready(t, dying, scopeWait)
	var terminating corev1.Namespace
	if h.kube.Get(h.ctx, client.ObjectKey{Name: scopeTerminating}, &terminating) != nil || terminating.UID != terminatingNS.UID {
		t.Fatal("test-owned terminating namespace could not be read")
	}
	h.scopeDelete(t, &terminating)
	h.poll(t, "observable test-owned namespace termination", time.Minute, func() bool {
		var ns corev1.Namespace
		var cm corev1.ConfigMap
		return h.kube.Get(h.ctx, client.ObjectKey{Name: scopeTerminating}, &ns) == nil &&
			ns.UID == terminating.UID && ns.DeletionTimestamp != nil && ns.Status.Phase == corev1.NamespaceTerminating &&
			h.kube.Get(h.ctx, client.ObjectKeyFromObject(hold), &cm) == nil && cm.UID == holdUID && cm.DeletionTimestamp != nil
	})
	h.update(t, second, func(a *paasv1alpha1.Application) { a.Spec.Resources.Memory = "192Mi" })
	h.ready(t, second, scopeWait)
	// The hold must still be observable when the survivor has converged.
	var stillTerminating corev1.Namespace
	if h.kube.Get(h.ctx, client.ObjectKey{Name: scopeTerminating}, &stillTerminating) != nil ||
		stillTerminating.UID != terminating.UID || stillTerminating.DeletionTimestamp == nil {
		t.Fatal("terminating namespace was not held during survivor reconciliation")
	}
	h.scopeReleaseHold(t, hold, holdUID)
	operatorAfter, currentPod := h.scopeOperator(t, image, imageID)
	if operatorBefore.UID != operatorAfter.UID || operatorBefore.Generation != operatorAfter.Generation ||
		!reflect.DeepEqual(operatorBefore.Spec, operatorAfter.Spec) || operatorPod.UID != currentPod.UID ||
		!reflect.DeepEqual(scopeRestarts(operatorPod), scopeRestarts(currentPod)) {
		t.Fatal("Operator configuration, pod identity or restart counts changed")
	}
	currentJob, currentBootstrapPod := h.scopeBootstrap(t, image, imageID)
	if job.UID != currentJob.UID || job.Generation != currentJob.Generation || !reflect.DeepEqual(job.Spec, currentJob.Spec) ||
		bootstrapPod.UID != currentBootstrapPod.UID || !reflect.DeepEqual(job.Status, currentJob.Status) {
		t.Fatal("bootstrap was changed or rerun after installation")
	}
	if !reflect.DeepEqual(rolesBefore, h.scopeRBAC(t)) {
		t.Fatal("RBAC changed after installation or per-namespace permissions were added")
	}
	if !reflect.DeepEqual(userBefore, h.scopeUserAccess(t)) {
		t.Fatal("unbound synthetic user permissions changed")
	}
	for _, ns := range []*corev1.Namespace{beforeNS, afterNS, emptyNS} {
		var current corev1.Namespace
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(ns), &current) != nil || current.UID != ns.UID ||
			!reflect.DeepEqual(current.Labels, ns.Labels) || !reflect.DeepEqual(current.Annotations, ns.Annotations) {
			t.Fatal("watching namespaces changed their identity or metadata")
		}
	}
	var namespacesAfter corev1.NamespaceList
	if h.kube.List(h.ctx, &namespacesAfter) != nil {
		t.Fatal("namespace boundary could not be checked")
	}
	namespaceBaseline := map[string]corev1.Namespace{}
	for _, ns := range namespacesBefore.Items {
		namespaceBaseline[ns.Name] = ns
	}
	createdNamespaces := map[string]types.UID{scopeBefore: beforeNS.UID, scopeAfter: afterNS.UID, scopeSystem: systemNS.UID, scopeEmpty: emptyNS.UID, scopeTerminating: terminatingNS.UID}
	for _, ns := range namespacesAfter.Items {
		if before, exists := namespaceBaseline[ns.Name]; exists {
			if ns.UID != before.UID || !reflect.DeepEqual(ns.Labels, before.Labels) || !reflect.DeepEqual(ns.Annotations, before.Annotations) {
				t.Fatal("installation adopted, relabeled or replaced an unrelated namespace")
			}
			delete(namespaceBaseline, ns.Name)
		} else if createdNamespaces[ns.Name] != ns.UID {
			t.Fatal("watching all namespaces created or adopted a namespace outside the test-owned set")
		}
	}
	if len(namespaceBaseline) != 0 {
		t.Fatal("an unrelated pre-existing namespace disappeared")
	}
	if len(h.scopeObjects(t, scopeEmpty)) != 0 {
		t.Fatal("an empty namespace acquired Application workloads or environment sources")
	}
	h.scopeUnchanged(t, []client.Object{cmBefore, secretBefore})
	t.Log("AC-2..AC-8 ordered packaged-identity assertions completed; no administrator reconciliation or simulated readiness")
}

func scopeString(s string) *string { return &s }

func scopeApplication(namespace, name string) *paasv1alpha1.Application {
	return &paasv1alpha1.Application{TypeMeta: metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       paasv1alpha1.ApplicationSpec{Image: "docker.io/library/nginx@sha256:de707b1306d43065f013aa76e07e2730dc380dd813e45cfd4d36a3cd54fc195d", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}}}
}

func newScopeHarness(t *testing.T) (*liveHarness, []*unstructured.Unstructured, string, string) {
	t.Helper()
	// Check consent before even loading kubeconfig. These inputs are not
	// authorization by themselves: the owner must also approve the live run.
	required := []string{"SCOPE_DESTRUCTIVE_CONSENT", "SCOPE_INSTALL_YAML", "SCOPE_INSTALL_SHA256", "SCOPE_SOURCE_REVISION", "SCOPE_OPERATOR_IMAGE", "SCOPE_IMAGE_ID", "SCOPE_KUBECONFIG", "SCOPE_K3S_CONTEXT"}
	for _, name := range required {
		if os.Getenv(name) == "" {
			t.Fatalf("live issue-34 acceptance requires explicit %s; no target was accessed", name)
		}
	}
	if os.Getenv("SCOPE_DESTRUCTIVE_CONSENT") != "issue-34-test-owned-resources" {
		t.Fatal("explicit destructive test-owned installation/cleanup consent is required")
	}
	filename := os.Getenv("SCOPE_INSTALL_YAML")
	if filepath.Base(filename) != "install.yaml" {
		t.Fatal("SCOPE_INSTALL_YAML must explicitly identify generated install.yaml")
	}
	body := scopeRead(t, filename, 8<<20)
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != os.Getenv("SCOPE_INSTALL_SHA256") {
		t.Fatal("generated package bytes do not match the explicitly expected SHA256")
	}
	source, image, imageID := os.Getenv("SCOPE_SOURCE_REVISION"), os.Getenv("SCOPE_OPERATOR_IMAGE"), os.Getenv("SCOPE_IMAGE_ID")
	if !regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`).MatchString(source) ||
		!regexp.MustCompile(`^sha256:[a-f0-9]{64}$`).MatchString(imageID) || image != "paas-engine/operator:"+source {
		t.Fatal("expected source/image identity must be full source-pinned local package identity")
	}
	metadata := map[string]string{}
	for _, line := range strings.Split(string(scopeRead(t, filepath.Join(filepath.Dir(filename), "metadata.txt"), 64<<10)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			if _, duplicate := metadata[key]; duplicate {
				t.Fatal("duplicate package metadata field")
			}
			metadata[key] = value
		}
	}
	if metadata["source_revision"] != source || metadata["image_reference"] != image || metadata["image_id"] != imageID || metadata["platform"] != "linux/arm64" {
		t.Fatal("package metadata differs from expected source, image identity or platform")
	}
	objects := scopePackage(t, body, image)
	ctrl.SetLogger(logr.Discard())
	rules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: os.Getenv("SCOPE_KUBECONFIG")}
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("SCOPE_K3S_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("explicit target configuration could not be loaded")
	}
	endpoint, err := url.Parse(config.Host)
	if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.RawQuery != "" ||
		(endpoint.Hostname() != "localhost" && endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "::1") ||
		config.Insecure || config.Proxy != nil || len(config.Impersonate.Groups) != 0 || config.Impersonate.UserName != "" {
		t.Fatal("target must be explicit TLS-verified loopback local k3s without proxy or impersonation")
	}
	// No environment proxy routing for a supposedly local target.
	config.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	config.Timeout = 15 * time.Second
	api, err := kubernetes.NewForConfig(config)
	if err != nil {
		t.Fatal("local discovery client setup failed")
	}
	version, err := api.Discovery().ServerVersion()
	if err != nil || version.GitVersion != "v1.37.1+k3s1" {
		t.Fatal("target must match approved local Kubernetes v1.37.1+k3s1")
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme, discoveryv1.AddToScheme, batchv1.AddToScheme, rbacv1.AddToScheme, admissionv1.AddToScheme, apiextensionsv1.AddToScheme, authorizationv1.AddToScheme} {
		if add(scheme) != nil {
			t.Fatal("acceptance API registration failed")
		}
	}
	kube, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("local target client setup failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &liveHarness{ctx: ctx, config: config, kube: kube, contextName: os.Getenv("SCOPE_K3S_CONTEXT"), runID: "issue34"}
	var nodes corev1.NodeList
	if kube.List(ctx, &nodes) != nil || len(nodes.Items) == 0 {
		t.Fatal("local target nodes unavailable for platform verification")
	}
	for _, node := range nodes.Items {
		info := node.Status.NodeInfo
		if info.OperatingSystem != "linux" || info.Architecture != "arm64" || info.KubeletVersion != "v1.37.1+k3s1" {
			t.Fatal("target node platform/version is not approved linux/arm64 local k3s")
		}
	}
	t.Logf("package SHA256=%s; source=%s; local k3s v1.37.1+k3s1 linux/arm64 verified", hex.EncodeToString(sum[:]), source)
	return h, objects, image, imageID
}

func scopeRead(t *testing.T, filename string, limit int64) []byte {
	t.Helper()
	f, err := os.Open(filename)
	if err != nil {
		t.Fatal("explicit package input could not be opened")
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(body)) > limit {
		t.Fatal("package input unreadable or exceeds bounded size")
	}
	return body
}

// Validate the exact fresh-install inventory before touching the target. The
// package objects are subsequently Create'd unchanged, never patched/applied.
func scopePackage(t *testing.T, body []byte, image string) []*unstructured.Unstructured {
	t.Helper()
	required := map[string]string{
		"CustomResourceDefinition//applications.paas.mhmirzaei.ir": "runtime",
		"ServiceAccount/paas-system/operator":                      "runtime",
		"ServiceAccount/paas-system/operator-bootstrap":            "bootstrap",
		"Service/paas-system/operator-webhook":                     "runtime",
		"ClusterRole//operator":                                    "runtime",
		"ClusterRoleBinding//operator":                             "runtime",
		"ClusterRole//operator-bootstrap":                          "bootstrap",
		"ClusterRoleBinding//operator-bootstrap":                   "bootstrap",
		"Role/paas-system/operator-bootstrap":                      "bootstrap",
		"RoleBinding/paas-system/operator-bootstrap":               "bootstrap",
		"Job/paas-system/operator-bootstrap":                       "bootstrap",
		"Deployment/paas-system/operator":                          "runtime",
	}
	expectedAPI := map[string]string{"CustomResourceDefinition": "apiextensions.k8s.io/v1", "ServiceAccount": "v1", "Service": "v1", "ClusterRole": rbacv1.SchemeGroupVersion.String(), "ClusterRoleBinding": rbacv1.SchemeGroupVersion.String(), "Role": rbacv1.SchemeGroupVersion.String(), "RoleBinding": rbacv1.SchemeGroupVersion.String(), "Job": "batch/v1", "Deployment": "apps/v1"}
	decoder := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(body), 4096)
	var objects []*unstructured.Unstructured
	for {
		var raw map[string]any
		err := decoder.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal("generated package is not valid Kubernetes YAML")
		}
		if len(raw) == 0 {
			continue
		}
		o := &unstructured.Unstructured{Object: raw}
		id := o.GetKind() + "/" + o.GetNamespace() + "/" + o.GetName()
		stage, exists := required[id]
		if !exists || o.GetAPIVersion() != expectedAPI[o.GetKind()] || o.GetLabels()[scopeStage] != stage ||
			o.GetUID() != "" || o.GetResourceVersion() != "" || len(o.GetOwnerReferences()) != 0 || len(o.GetFinalizers()) != 0 {
			t.Fatal("package contains duplicate, unexpected, unstaged or pre-owned resources")
		}
		delete(required, id)
		switch o.GetKind() {
		case "Role", "ClusterRole":
			var role rbacv1.ClusterRole
			if runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &role) != nil {
				t.Fatal("packaged permission rules could not be decoded")
			}
			if role.AggregationRule != nil {
				t.Fatal("packaged permission rules must not use aggregation")
			}
			scopeRules(t, o.GetName(), o.GetKind(), role.Rules)
		case "RoleBinding", "ClusterRoleBinding":
			var binding rbacv1.ClusterRoleBinding
			if runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &binding) != nil ||
				binding.RoleRef != (rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: strings.TrimSuffix(o.GetKind(), "Binding"), Name: o.GetName()}) ||
				!reflect.DeepEqual(binding.Subjects, []rbacv1.Subject{{Kind: "ServiceAccount", Name: o.GetName(), Namespace: scopeSystem}}) {
				t.Fatal("packaged bindings must bind only their distinct packaged ServiceAccounts")
			}
		case "Job", "Deployment":
			var pod corev1.PodTemplateSpec
			template, found, err := unstructured.NestedMap(raw, "spec", "template")
			if err != nil || !found || runtime.DefaultUnstructuredConverter.FromUnstructured(template, &pod) != nil {
				t.Fatal("packaged workload template is malformed")
			}
			if pod.Spec.ServiceAccountName != o.GetName() || len(pod.Spec.Containers) != 1 || len(pod.Spec.InitContainers) != 0 || pod.Spec.HostNetwork {
				t.Fatal("packaged workload does not use its distinct single-container identity")
			}
			c := pod.Spec.Containers[0]
			if c.Image != image || c.ImagePullPolicy != corev1.PullNever || len(c.Command) != 0 || len(c.Env) != 0 || len(c.EnvFrom) != 0 {
				t.Fatal("packaged workload changes expected source image execution")
			}
			want := []string{"--all-namespaces", "--ingress-class=traefik", "--network-mode=http", "--traefik-http-entrypoint=web", "--traefik-https-entrypoint=websecure", "--traefik-certificate-resolver=letsencrypt"}
			if o.GetKind() == "Job" {
				want = append(want, "--bootstrap-only")
			} else {
				want = append(want, "--cert-dir=/tmp/k8s-webhook-server/serving-certs", "--webhook-port=9443", "--health-address=:8081")
			}
			got := append([]string(nil), c.Args...)
			sort.Strings(got)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatal("both packaged workloads must explicitly select all namespaces without restricted arguments")
			}
		}
		objects = append(objects, o)
	}
	if len(required) != 0 {
		t.Fatal("generated cluster-wide package is missing required resources")
	}
	return objects
}

func scopeRules(t *testing.T, name, kind string, rules []rbacv1.PolicyRule) {
	t.Helper()
	allowed := map[string]bool{}
	grant := func(group, resources, verbs, names string) {
		for _, resource := range strings.Split(resources, ",") {
			for _, verb := range strings.Split(verbs, ",") {
				allowed[group+"|"+resource+"|"+verb+"|"+names] = true
			}
		}
	}
	if name == "operator" {
		grant("", "configmaps,secrets,services", "create,delete,get,list,patch,watch", "")
		grant("", "pods", "get,list,watch", "")
		grant("apps", "deployments", "create,get,list,patch,watch", "")
		grant("apps", "replicasets", "get,list,watch", "")
		grant("networking.k8s.io", "ingresses", "create,delete,get,list,patch,watch", "")
		grant("traefik.io", "middlewares", "create,delete,get,list,patch,watch", "")
		grant("paas.mhmirzaei.ir", "applications", "get,list,watch", "")
		grant("paas.mhmirzaei.ir", "applications/status", "get,patch,update", "")
	} else if kind == "Role" {
		grant("", "secrets", "create", "")
		grant("", "secrets", "get,patch", "operator-webhook-tls")
	} else {
		// Bootstrap may prepare its system namespace, never runtime namespaces.
		grant("", "namespaces", "get,create", "")
		grant("admissionregistration.k8s.io", "validatingwebhookconfigurations", "create", "")
		grant("admissionregistration.k8s.io", "validatingwebhookconfigurations", "get,update,patch", "operator-validating-webhook")
	}
	actual := map[string]bool{}
	for _, rule := range rules {
		if len(rule.NonResourceURLs) != 0 || len(rule.ResourceNames) > 1 || len(rule.APIGroups) == 0 || len(rule.Resources) == 0 || len(rule.Verbs) == 0 {
			t.Fatal("package contains unrelated or malformed permission rules")
		}
		names := strings.Join(rule.ResourceNames, ",")
		for _, group := range rule.APIGroups {
			for _, resource := range rule.Resources {
				for _, verb := range rule.Verbs {
					key := group + "|" + resource + "|" + verb + "|" + names
					if !allowed[key] {
						t.Fatal("package grants an unrelated permission or wildcard")
					}
					actual[key] = true
				}
			}
		}
	}
	// Runtime must exactly match existing responsibilities. Bootstrap may
	// remove no-longer-needed namespace grants in cluster-wide mode.
	if name == "operator" && !reflect.DeepEqual(actual, allowed) {
		t.Fatal("runtime ClusterRole is missing an existing controller responsibility")
	}
}

func (h *liveHarness) preflightScope(t *testing.T, objects []*unstructured.Unstructured) {
	t.Helper()
	checkAbsent := func(object client.Object) {
		if !apierrors.IsNotFound(h.kube.Get(h.ctx, client.ObjectKeyFromObject(object), object)) {
			t.Fatal("fresh-install fixed resource conflict or unreadable preflight; no writes performed")
		}
	}
	for _, namespace := range []string{scopeSystem, scopeBefore, scopeAfter, scopeTerminating, scopeEmpty} {
		checkAbsent(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}})
	}
	for _, object := range objects {
		checkAbsent(object.DeepCopy())
	}
	checkAbsent(&admissionv1.ValidatingWebhookConfiguration{ObjectMeta: metav1.ObjectMeta{Name: "operator-validating-webhook"}})
	checkAbsent(&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "operator-webhook-tls", Namespace: scopeSystem}})
}

func (h *liveHarness) scopeCreate(t *testing.T, object client.Object) {
	t.Helper()
	if h.kube.Create(h.ctx, object) != nil {
		t.Fatal("test-owned Create failed; no existing object was adopted or changed")
	}
	if object.GetUID() == "" {
		t.Fatal("created fixture lacks a server identity")
	}
	// Server-defaulted snapshots must be used, not submitted object bytes.
	key, uid := client.ObjectKeyFromObject(object), object.GetUID()
	h.scopeCleanup(t, object, key, uid)
}

func (h *liveHarness) scopeCleanup(t *testing.T, object client.Object, key client.ObjectKey, uid types.UID) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		current := object.DeepCopyObject().(client.Object)
		err := h.kube.Get(ctx, key, current)
		if apierrors.IsNotFound(err) {
			return
		}
		if err != nil || current.GetUID() != uid {
			t.Error("cleanup identity unreadable or replaced; object preserved")
			return
		}
		if current.GetObjectKind().GroupVersionKind().Kind == "CustomResourceDefinition" {
			var apps paasv1alpha1.ApplicationList
			if h.kube.List(ctx, &apps) != nil || len(apps.Items) != 0 {
				t.Error("created CRD preserved because remaining Application ownership cannot be excluded")
				return
			}
		}
		if err := h.kube.Delete(ctx, current, client.Preconditions{UID: &uid}); err != nil && !apierrors.IsNotFound(err) {
			t.Error("UID-preconditioned test-owned cleanup failed")
			return
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			copy := object.DeepCopyObject().(client.Object)
			err := h.kube.Get(ctx, key, copy)
			if apierrors.IsNotFound(err) {
				return
			}
			if err != nil || copy.GetUID() != uid {
				t.Error("cleanup observation failed or identity was replaced; replacement preserved")
				return
			}
			select {
			case <-ctx.Done():
				t.Error("bounded test-owned cleanup did not complete; no forced deletion attempted")
				return
			case <-ticker.C:
			}
		}
	})
}

func (h *liveHarness) scopeDelete(t *testing.T, object client.Object) {
	t.Helper()
	uid := object.GetUID()
	if uid == "" {
		t.Fatal("refusing deletion without a created UID")
	}
	if err := h.kube.Delete(h.ctx, object, client.Preconditions{UID: &uid}); err != nil && !apierrors.IsNotFound(err) {
		t.Fatal("UID-preconditioned fixture deletion failed")
	}
}

func (h *liveHarness) scopeNamespace(t *testing.T, name string) *corev1.Namespace {
	t.Helper()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
	h.scopeCreate(t, ns)
	uid := ns.UID
	if h.kube.Get(h.ctx, client.ObjectKey{Name: name}, ns) != nil || ns.UID != uid || ns.Status.Phase != corev1.NamespaceActive {
		t.Fatal("new test-owned namespace did not become active")
	}
	return ns
}

func (h *liveHarness) scopeApp(t *testing.T, app *paasv1alpha1.Application) *paasv1alpha1.Application {
	t.Helper()
	want := app.Spec.DeepCopy()
	h.scopeCreate(t, app)
	if !reflect.DeepEqual(want, &app.Spec) {
		t.Fatal("persisted Application does not match submitted fixture")
	}
	return app
}

func (h *liveHarness) scopeBootstrapOutputs(t *testing.T, job *batchv1.Job) {
	t.Helper()
	var ca []byte
	for _, object := range []client.Object{
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "operator-webhook-tls", Namespace: scopeSystem}},
		&admissionv1.ValidatingWebhookConfiguration{ObjectMeta: metav1.ObjectMeta{Name: "operator-validating-webhook"}},
	} {
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(object), object) != nil || object.GetUID() == "" ||
			object.GetLabels()["app.kubernetes.io/managed-by"] != "paas-engine" || object.GetCreationTimestamp().Time.Before(job.CreationTimestamp.Time) ||
			len(object.GetOwnerReferences()) != 0 || object.GetDeletionTimestamp() != nil {
			t.Fatal("packaged bootstrap did not create its required managed outputs")
		}
		switch output := object.(type) {
		case *corev1.Secret:
			ca = output.Data["ca.crt"]
			if len(ca) == 0 || output.Type != corev1.SecretTypeTLS {
				t.Fatal("packaged bootstrap TLS output is incomplete")
			}
		case *admissionv1.ValidatingWebhookConfiguration:
			if len(output.Webhooks) != 1 || !bytes.Equal(output.Webhooks[0].ClientConfig.CABundle, ca) {
				t.Fatal("bootstrap webhook and TLS output do not share the same installation identity")
			}
		}
		h.scopeCleanup(t, object.DeepCopyObject().(client.Object), client.ObjectKeyFromObject(object), object.GetUID())
	}
}

func (h *liveHarness) scopeBootstrap(t *testing.T, image, imageID string) (*batchv1.Job, *corev1.Pod) {
	t.Helper()
	var job batchv1.Job
	var result *corev1.Pod
	h.poll(t, "actual packaged bootstrap Job execution", scopeWait, func() bool {
		if h.kube.Get(h.ctx, client.ObjectKey{Namespace: scopeSystem, Name: "operator-bootstrap"}, &job) != nil ||
			job.Spec.Template.Spec.ServiceAccountName != "operator-bootstrap" || job.Status.Succeeded != 1 || job.Status.Active != 0 {
			return false
		}
		var pods corev1.PodList
		if h.kube.List(h.ctx, &pods, client.InNamespace(scopeSystem), client.MatchingLabels{"batch.kubernetes.io/job-name": job.Name}) != nil || len(pods.Items) != 1 {
			return false
		}
		pod := &pods.Items[0]
		if !controlledBy(pod, "Job", &job) || pod.Status.Phase != corev1.PodSucceeded || pod.Spec.ServiceAccountName != "operator-bootstrap" ||
			len(pod.Spec.Containers) != 1 || pod.Spec.Containers[0].Image != image ||
			!reflect.DeepEqual(pod.Spec.Containers[0].Args, job.Spec.Template.Spec.Containers[0].Args) || len(pod.Status.ContainerStatuses) != 1 {
			return false
		}
		status := pod.Status.ContainerStatuses[0]
		if status.State.Terminated == nil || status.State.Terminated.ExitCode != 0 || !strings.Contains(status.ImageID, imageID) {
			return false
		}
		result = pod.DeepCopy()
		return true
	})
	return job.DeepCopy(), result
}

func (h *liveHarness) scopeOperator(t *testing.T, image, imageID string) (*appsv1.Deployment, *corev1.Pod) {
	t.Helper()
	var deployment appsv1.Deployment
	var result *corev1.Pod
	h.poll(t, "packaged runtime Manager readiness under its ServiceAccount", scopeWait, func() bool {
		if h.kube.Get(h.ctx, client.ObjectKey{Namespace: scopeSystem, Name: "operator"}, &deployment) != nil ||
			deployment.Spec.Selector == nil || deployment.Spec.Template.Spec.ServiceAccountName != "operator" ||
			deployment.Status.ObservedGeneration != deployment.Generation || deployment.Status.Replicas != 1 ||
			deployment.Status.UpdatedReplicas != 1 || deployment.Status.AvailableReplicas != 1 || deployment.Status.ReadyReplicas != 1 {
			return false
		}
		var pods corev1.PodList
		if h.kube.List(h.ctx, &pods, client.InNamespace(scopeSystem), client.MatchingLabels(deployment.Spec.Selector.MatchLabels)) != nil {
			return false
		}
		live := 0
		for i := range pods.Items {
			pod := &pods.Items[i]
			if pod.DeletionTimestamp != nil {
				continue
			}
			live++
			owner := metav1.GetControllerOf(pod)
			if owner == nil || owner.Kind != "ReplicaSet" || pod.Spec.ServiceAccountName != "operator" ||
				pod.Status.Phase != corev1.PodRunning || len(pod.Spec.Containers) != 1 || pod.Spec.Containers[0].Image != image ||
				!reflect.DeepEqual(pod.Spec.Containers[0].Args, deployment.Spec.Template.Spec.Containers[0].Args) ||
				len(pod.Status.ContainerStatuses) != 1 {
				return false
			}
			var rs appsv1.ReplicaSet
			if h.kube.Get(h.ctx, client.ObjectKey{Namespace: scopeSystem, Name: owner.Name}, &rs) != nil || rs.UID != owner.UID || !controlledBy(&rs, "Deployment", &deployment) {
				return false
			}
			status := pod.Status.ContainerStatuses[0]
			if !status.Ready || status.State.Running == nil || !strings.Contains(status.ImageID, imageID) {
				return false
			}
			result = pod.DeepCopy()
		}
		return live == 1 && result != nil
	})
	return deployment.DeepCopy(), result
}

func scopeRestarts(pod *corev1.Pod) map[string]int32 {
	result := map[string]int32{}
	for _, status := range append(append([]corev1.ContainerStatus(nil), pod.Status.InitContainerStatuses...), pod.Status.ContainerStatuses...) {
		result[status.Name] = status.RestartCount
	}
	return result
}

// Review requests ask the API authorizer about identities; they do not create
// bindings, impersonate a user client, or perform any controller operation.
func (h *liveHarness) scopeAccess(t *testing.T, user string, groups []string, attributes authorizationv1.ResourceAttributes) bool {
	t.Helper()
	review := &authorizationv1.SubjectAccessReview{Spec: authorizationv1.SubjectAccessReviewSpec{User: user, Groups: groups, ResourceAttributes: &attributes}}
	if h.kube.Create(h.ctx, review) != nil || review.Status.EvaluationError != "" {
		t.Fatal("target authorization review unavailable; permissions cannot be claimed")
	}
	return review.Status.Allowed && !review.Status.Denied
}

func (h *liveHarness) scopeUserAccess(t *testing.T) []bool {
	t.Helper()
	var result []bool
	for _, attributes := range []authorizationv1.ResourceAttributes{
		{Verb: "create", Resource: "namespaces"},
		{Verb: "create", Group: paasv1alpha1.GroupVersion.Group, Resource: "applications", Namespace: scopeBefore},
		{Verb: "create", Group: paasv1alpha1.GroupVersion.Group, Resource: "applications", Namespace: scopeAfter},
		{Verb: "get", Group: paasv1alpha1.GroupVersion.Group, Resource: "applications", Namespace: scopeAfter},
	} {
		allowed := h.scopeAccess(t, "issue34-unbound-synthetic-user", []string{"system:authenticated"}, attributes)
		if allowed {
			t.Fatal("unbound synthetic user has unexpected namespace/Application privileges; target is not a suitable isolated fixture")
		}
		result = append(result, allowed)
	}
	return result
}

func (h *liveHarness) scopeRuntimeAccess(t *testing.T) {
	t.Helper()
	type operations struct{ group, resources, verbs string }
	for _, operation := range []operations{
		{"", "configmaps,secrets,services", "create,delete,get,list,patch,watch"},
		{"", "pods", "get,list,watch"},
		{"apps", "deployments", "create,get,list,patch,watch"},
		{"apps", "replicasets", "get,list,watch"},
		{"networking.k8s.io", "ingresses", "create,delete,get,list,patch,watch"},
		{paasv1alpha1.GroupVersion.Group, "applications", "get,list,watch"},
		{paasv1alpha1.GroupVersion.Group, "applications/status", "get,patch,update"},
	} {
		for _, resource := range strings.Split(operation.resources, ",") {
			res, subresource, _ := strings.Cut(resource, "/")
			for _, verb := range strings.Split(operation.verbs, ",") {
				if !h.scopeAccess(t, "system:serviceaccount:paas-system:operator", []string{"system:serviceaccounts", "system:serviceaccounts:paas-system", "system:authenticated"},
					authorizationv1.ResourceAttributes{Namespace: scopeAfter, Verb: verb, Group: operation.group, Resource: res, Subresource: subresource}) {
					t.Fatal("packaged runtime identity lacks a required operation in a future namespace")
				}
			}
		}
	}
	for _, attributes := range []authorizationv1.ResourceAttributes{
		{Resource: "namespaces", Verb: "create"}, {Resource: "namespaces", Verb: "delete"},
		{Resource: "nodes", Verb: "get"},
		{Group: rbacv1.GroupName, Resource: "rolebindings", Namespace: scopeAfter, Verb: "create"},
		{Group: rbacv1.GroupName, Resource: "clusterrolebindings", Verb: "create"},
		{Group: "admissionregistration.k8s.io", Resource: "validatingwebhookconfigurations", Verb: "create"},
	} {
		if h.scopeAccess(t, "system:serviceaccount:paas-system:operator", []string{"system:serviceaccounts", "system:serviceaccounts:paas-system", "system:authenticated"}, attributes) {
			t.Fatal("runtime identity has unrelated effective privileges")
		}
	}
	if h.scopeAccess(t, "system:serviceaccount:paas-system:operator-bootstrap", []string{"system:serviceaccounts", "system:serviceaccounts:paas-system", "system:authenticated"},
		authorizationv1.ResourceAttributes{Namespace: scopeAfter, Group: paasv1alpha1.GroupVersion.Group, Resource: "applications", Verb: "get"}) {
		t.Fatal("bootstrap identity also has runtime privileges")
	}
}

func (h *liveHarness) scopeRBAC(t *testing.T) []client.Object {
	t.Helper()
	var objects []client.Object
	for _, list := range []client.ObjectList{&rbacv1.RoleList{}, &rbacv1.RoleBindingList{}, &rbacv1.ClusterRoleList{}, &rbacv1.ClusterRoleBindingList{}} {
		if h.kube.List(h.ctx, list) != nil {
			t.Fatal("RBAC baseline could not be observed")
		}
		items, err := meta.ExtractList(list)
		if err != nil {
			t.Fatal("RBAC baseline decoding failed")
		}
		for _, item := range items {
			objects = append(objects, item.(client.Object).DeepCopyObject().(client.Object))
		}
	}
	sort.Slice(objects, func(i, j int) bool { return scopeObjectID(objects[i]) < scopeObjectID(objects[j]) })
	return objects
}

func scopeObjectID(o client.Object) string {
	// Type, namespace and name are used only internally; never emit real names.
	kind := reflect.TypeOf(o).Elem().Name()
	if u, ok := o.(*unstructured.Unstructured); ok {
		kind = u.GetKind()
	}
	return kind + "/" + o.GetNamespace() + "/" + o.GetName()
}

func scopeInstalledRBAC(t *testing.T, before, after []client.Object, packageObjects []*unstructured.Unstructured) {
	t.Helper()
	existing := map[string]client.Object{}
	for _, object := range before {
		existing[scopeObjectID(object)] = object
	}
	added := map[string]*unstructured.Unstructured{}
	for _, object := range packageObjects {
		if strings.HasSuffix(object.GetKind(), "Role") || strings.HasSuffix(object.GetKind(), "RoleBinding") {
			added[scopeObjectID(object)] = object
		}
	}
	for _, object := range after {
		id := scopeObjectID(object)
		if baseline, found := existing[id]; found {
			if !reflect.DeepEqual(baseline, object) {
				t.Fatal("installation changed existing authorization resources")
			}
			delete(existing, id)
			continue
		}
		expected, allowed := added[id]
		if !allowed {
			t.Fatal("installation added authorization outside the packaged ServiceAccount grants")
		}
		actual, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
		if err != nil || !reflect.DeepEqual(actual["rules"], expected.Object["rules"]) ||
			!reflect.DeepEqual(actual["roleRef"], expected.Object["roleRef"]) || !reflect.DeepEqual(actual["subjects"], expected.Object["subjects"]) {
			t.Fatal("installed permission rules or subjects differ from the unchanged package")
		}
		delete(added, id)
	}
	if len(existing) != 0 || len(added) != 0 {
		t.Fatal("installation removed existing authorization or omitted packaged grants")
	}
}

func (h *liveHarness) scopeObjects(t *testing.T, namespace string) []client.Object {
	t.Helper()
	var result []client.Object
	for _, list := range []client.ObjectList{&paasv1alpha1.ApplicationList{}, &appsv1.DeploymentList{}, &appsv1.ReplicaSetList{}, &corev1.PodList{}, &corev1.ConfigMapList{}, &corev1.SecretList{}, &corev1.ServiceList{}, &networkingv1.IngressList{}} {
		if h.kube.List(h.ctx, list, client.InNamespace(namespace)) != nil {
			t.Fatal("fixture resource inventory could not be observed")
		}
		items, err := meta.ExtractList(list)
		if err != nil {
			t.Fatal("fixture resource inventory decoding failed")
		}
		for _, item := range items {
			o := item.(client.Object)
			// Kubernetes injects this certificate into every namespace.
			if _, ok := o.(*corev1.ConfigMap); ok && o.GetName() == "kube-root-ca.crt" {
				continue
			}
			result = append(result, o.DeepCopyObject().(client.Object))
		}
	}
	return result
}

func (h *liveHarness) scopeOwnedClosure(t *testing.T, app *paasv1alpha1.Application) []client.Object {
	t.Helper()
	all := h.scopeObjects(t, app.Namespace)
	owned := map[types.UID]bool{app.UID: true}
	result := []client.Object{app.DeepCopy()}
	// Application -> Deployment -> ReplicaSet -> Pod. Include all old rollout
	// revisions as well as managed environment/network objects.
	for changed := true; changed; {
		changed = false
		for _, o := range all {
			ref := metav1.GetControllerOf(o)
			if ref != nil && owned[ref.UID] && !owned[o.GetUID()] {
				owned[o.GetUID()] = true
				result = append(result, o.DeepCopyObject().(client.Object))
				changed = true
			}
		}
	}
	return result
}

func (h *liveHarness) scopeSnapshot(t *testing.T, execution liveExecution) []client.Object {
	t.Helper()
	result := []client.Object{execution.app.DeepCopy(), execution.deployment.DeepCopy(), execution.pod.DeepCopy()}
	if owner := metav1.GetControllerOf(execution.pod); owner != nil {
		var rs appsv1.ReplicaSet
		if h.kube.Get(h.ctx, client.ObjectKey{Namespace: execution.app.Namespace, Name: owner.Name}, &rs) != nil || rs.UID != owner.UID {
			t.Fatal("second fixture ReplicaSet snapshot unavailable")
		}
		result = append(result, rs.DeepCopy())
	}
	return result
}

func (h *liveHarness) scopeUnchanged(t *testing.T, objects []client.Object) {
	t.Helper()
	for _, before := range objects {
		current := before.DeepCopyObject().(client.Object)
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(before), current) != nil || current.GetUID() != before.GetUID() {
			t.Fatal("isolated fixture identity changed or became unavailable")
		}
		switch b := before.(type) {
		case *paasv1alpha1.Application:
			c := current.(*paasv1alpha1.Application)
			if c.Generation != b.Generation || !reflect.DeepEqual(c.Spec, b.Spec) || !reflect.DeepEqual(c.Status, b.Status) {
				t.Fatal("other Application spec/status changed")
			}
		case *corev1.Pod:
			c := current.(*corev1.Pod)
			if !reflect.DeepEqual(c.Spec, b.Spec) || !reflect.DeepEqual(scopeRestarts(c), scopeRestarts(b)) {
				t.Fatal("other Application pod execution changed")
			}
		case *appsv1.Deployment:
			c := current.(*appsv1.Deployment)
			if c.Generation != b.Generation || !reflect.DeepEqual(c.Spec, b.Spec) {
				t.Fatal("other Application Deployment changed")
			}
		case *appsv1.ReplicaSet:
			if !reflect.DeepEqual(current.(*appsv1.ReplicaSet).Spec, b.Spec) {
				t.Fatal("other Application ReplicaSet changed")
			}
		default:
			if !reflect.DeepEqual(current, before) {
				t.Fatal("external synthetic source data, metadata or ownership changed")
			}
		}
	}
}

func (h *liveHarness) scopeReleaseHold(t *testing.T, hold *corev1.ConfigMap, uid types.UID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var current corev1.ConfigMap
	err := h.kube.Get(ctx, client.ObjectKeyFromObject(hold), &current)
	if apierrors.IsNotFound(err) {
		return
	}
	if err != nil || current.UID != uid {
		t.Error("hold cleanup identity could not be confirmed; object preserved")
		return
	}
	before := current.DeepCopy()
	var retained []string
	for _, finalizer := range current.Finalizers {
		if finalizer != "acceptance.paas.mhmirzaei.ir/hold" {
			retained = append(retained, finalizer)
		}
	}
	if reflect.DeepEqual(retained, current.Finalizers) {
		return
	}
	current.Finalizers = retained
	if h.kube.Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})) != nil {
		t.Error("test-owned hold finalizer could not be released; no foreign finalizers changed")
	}
}

func (h *liveHarness) scopeEnvironment(t *testing.T, app *paasv1alpha1.Application) {
	t.Helper()
	var external []client.Object
	for _, kind := range []string{"ConfigMap", "Secret"} {
		name := "scope-base-" + strings.ToLower(kind)
		newBase := func(namespace, sourceName, value string) client.Object {
			metadata := metav1.ObjectMeta{Name: sourceName, Namespace: namespace}
			if kind == "Secret" {
				return &corev1.Secret{ObjectMeta: metadata, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"SCOPE_BASE": []byte(value)}}
			}
			return &corev1.ConfigMap{ObjectMeta: metadata, Data: map[string]string{"SCOPE_BASE": value}}
		}
		// The same source name contains deliberately different values before
		// and after installation. It cannot serve as a cross-namespace fallback.
		decoy := newBase(scopeBefore, name, "synthetic-other-namespace")
		base := newBase(scopeAfter, name, "synthetic-base-v1")
		h.scopeCreate(t, decoy)
		h.scopeCreate(t, base)
		decoyBefore, baseBefore := decoy.DeepCopyObject().(client.Object), base.DeepCopyObject().(client.Object)
		h.update(t, app, func(a *paasv1alpha1.Application) {
			a.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: kind, Name: name}
			if json.Unmarshal([]byte(`[{"name":"SCOPE_PUBLIC","value":"synthetic-public"},{"name":"SCOPE_SECRET","value":"synthetic-secret","secret":true},{"name":"SCOPE_BASE","value":"synthetic-overlay","overwrite":false}]`), &a.Spec.Env) != nil {
				t.Fatal("synthetic env fixture could not be decoded")
			}
		})
		first := h.ready(t, app, scopeWait)
		h.scopeEffectiveEnvironment(t, first, map[string]string{"SCOPE_PUBLIC": "synthetic-public", "SCOPE_SECRET": "synthetic-secret", "SCOPE_BASE": "synthetic-base-v1"})
		h.scopeUnchanged(t, []client.Object{baseBefore, decoyBefore})
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.Env[2].Overwrite = true })
		overlay := h.ready(t, app, scopeWait)
		h.scopeEffectiveEnvironment(t, overlay, map[string]string{"SCOPE_PUBLIC": "synthetic-public", "SCOPE_SECRET": "synthetic-secret", "SCOPE_BASE": "synthetic-overlay"})
		h.scopeUnchanged(t, []client.Object{baseBefore, decoyBefore})
		// Source-only changes must enqueue the Application without changing its
		// generation. Remove the overlay first so the new base is observable.
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.Env[2].Overwrite = false })
		old := h.ready(t, app, scopeWait)
		beforePatch := base.DeepCopyObject().(client.Object)
		switch b := base.(type) {
		case *corev1.ConfigMap:
			b.Data["SCOPE_BASE"] = "synthetic-base-v2"
		case *corev1.Secret:
			b.Data["SCOPE_BASE"] = []byte("synthetic-base-v2")
		}
		if h.kube.Patch(h.ctx, base, client.MergeFromWithOptions(beforePatch, client.MergeFromWithOptimisticLock{})) != nil {
			t.Fatal("test-owned base source update failed")
		}
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), base) != nil || base.GetUID() != baseBefore.GetUID() {
			t.Fatal("updated source identity changed")
		}
		baseAfter := base.DeepCopyObject().(client.Object)
		var changed liveExecution
		h.poll(t, "source-change watch and fresh same-generation execution", scopeWait, func() bool {
			var ok bool
			changed, ok = h.observe(app)
			return ok && changed.app.Generation == old.app.Generation && changed.pod.UID != old.pod.UID &&
				changed.deployment.Spec.Template.Annotations["paas.mhmirzaei.ir/base-version"] == base.GetResourceVersion()
		})
		h.scopeEffectiveEnvironment(t, changed, map[string]string{"SCOPE_PUBLIC": "synthetic-public", "SCOPE_SECRET": "synthetic-secret", "SCOPE_BASE": "synthetic-base-v2"})
		h.scopeUnchanged(t, []client.Object{baseAfter, decoyBefore})
		// A source present ONLY in another namespace must not satisfy baseEnv.
		missingName := name + "-recovery"
		missingDecoy := newBase(scopeBefore, missingName, "synthetic-wrong-namespace")
		h.scopeCreate(t, missingDecoy)
		missingDecoyBefore := missingDecoy.DeepCopyObject().(client.Object)
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.BaseEnv.Name = missingName })
		h.scopeNotReady(t, app, "ReconcileFailed")
		recovered := newBase(scopeAfter, missingName, "synthetic-recovered")
		h.scopeCreate(t, recovered)
		recoveredBefore := recovered.DeepCopyObject().(client.Object)
		execution := h.ready(t, app, scopeWait)
		h.scopeEffectiveEnvironment(t, execution, map[string]string{"SCOPE_PUBLIC": "synthetic-public", "SCOPE_SECRET": "synthetic-secret", "SCOPE_BASE": "synthetic-recovered"})
		// Optional networking is exercised using nginx's real listening port,
		// EndpointSlice/Pod backend and owned Service/Ingress wiring.
		h.update(t, app, func(a *paasv1alpha1.Application) { port := int32(80); a.Spec.Port = &port })
		serviceOnly := h.ready(t, app, scopeWait)
		if serviceOnly.service == nil || serviceOnly.ingress != nil {
			t.Fatal("optional Service-only execution did not converge")
		}
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.Domain = scopeString("scope-nginx.local") })
		withIngress := h.ready(t, app, scopeWait)
		if withIngress.ingress == nil || withIngress.service == nil {
			t.Fatal("optional owned Ingress/Service did not converge")
		}
		oldIngress, oldService := withIngress.ingress.DeepCopy(), withIngress.service.DeepCopy()
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.Domain = nil })
		h.ready(t, app, scopeWait)
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.Port = nil })
		withoutNetwork := h.ready(t, app, scopeWait)
		h.poll(t, "retirement of removed optional network objects", time.Minute, func() bool {
			return apierrors.IsNotFound(h.kube.Get(h.ctx, client.ObjectKeyFromObject(oldIngress), &networkingv1.Ingress{})) &&
				apierrors.IsNotFound(h.kube.Get(h.ctx, client.ObjectKeyFromObject(oldService), &corev1.Service{}))
		})
		h.scopeUnchanged(t, []client.Object{baseAfter, decoyBefore, recoveredBefore, missingDecoyBefore})
		h.update(t, app, func(a *paasv1alpha1.Application) { a.Spec.BaseEnv = nil; a.Spec.Env = nil })
		cleared := h.ready(t, app, scopeWait)
		if len(cleared.pod.Spec.Containers[0].Env) != 0 || len(cleared.pod.Spec.Containers[0].EnvFrom) != 0 {
			t.Fatal("removed environment references remained in the actual pod")
		}
		sources := runtimeEnvironmentSources(withoutNetwork)
		h.poll(t, "obsolete owned environment source retirement", time.Minute, func() bool {
			for _, source := range sources {
				copy := source.DeepCopyObject().(client.Object)
				if !apierrors.IsNotFound(h.kube.Get(h.ctx, client.ObjectKeyFromObject(source), copy)) {
					return false
				}
			}
			return true
		})
		external = append(external, baseAfter, decoyBefore, recoveredBefore, missingDecoyBefore)
	}
	h.scopeUnchanged(t, external)
}

// Resolve effective references from the real current Pod, never from a fake
// workload or an administrator-patched status. Only synthetic values are
// compared in memory; neither Secret values nor raw objects are printed.
func (h *liveHarness) scopeEffectiveEnvironment(t *testing.T, execution liveExecution, want map[string]string) {
	t.Helper()
	pod, app := execution.pod, execution.app
	actual := pod.Spec.Containers[0]
	template := execution.deployment.Spec.Template.Spec.Containers[0]
	if !reflect.DeepEqual(actual.Env, template.Env) || !reflect.DeepEqual(actual.EnvFrom, template.EnvFrom) || len(actual.EnvFrom) != 1 || app.Spec.BaseEnv == nil {
		t.Fatal("actual pod environment does not match current same-namespace references")
	}
	values := map[string]string{}
	readSource := func(kind, name string, owned bool) map[string]string {
		if name == "" {
			t.Fatal("empty environment source reference")
		}
		key := client.ObjectKey{Namespace: app.Namespace, Name: name}
		data := map[string]string{}
		var object client.Object
		if kind == "Secret" {
			var secret corev1.Secret
			if h.kube.Get(h.ctx, key, &secret) != nil {
				t.Fatal("same-namespace synthetic Secret reference unavailable")
			}
			object = &secret
			for k, v := range secret.Data {
				data[k] = string(v)
			}
		} else {
			var cm corev1.ConfigMap
			if h.kube.Get(h.ctx, key, &cm) != nil {
				t.Fatal("same-namespace synthetic ConfigMap reference unavailable")
			}
			object = &cm
			for k, v := range cm.Data {
				data[k] = v
			}
		}
		if owned && !controlledBy(object, "Application", app) {
			t.Fatal("managed environment reference is not owned by this namespaced Application")
		}
		if !owned && len(object.GetOwnerReferences()) != 0 {
			t.Fatal("external base source was adopted")
		}
		return data
	}
	from := actual.EnvFrom[0]
	if from.Prefix != "" {
		t.Fatal("unexpected base source prefix")
	}
	if app.Spec.BaseEnv.Kind == "Secret" {
		if from.SecretRef == nil || from.SecretRef.Name != app.Spec.BaseEnv.Name || from.ConfigMapRef != nil || (from.SecretRef.Optional != nil && *from.SecretRef.Optional) {
			t.Fatal("baseEnv is not the required same-namespace Secret")
		}
		values = readSource("Secret", from.SecretRef.Name, false)
	} else {
		if from.ConfigMapRef == nil || from.ConfigMapRef.Name != app.Spec.BaseEnv.Name || from.SecretRef != nil || (from.ConfigMapRef.Optional != nil && *from.ConfigMapRef.Optional) {
			t.Fatal("baseEnv is not the required same-namespace ConfigMap")
		}
		values = readSource("ConfigMap", from.ConfigMapRef.Name, false)
	}
	expectedKinds := map[string]string{"SCOPE_PUBLIC": "ConfigMap", "SCOPE_SECRET": "Secret"}
	if app.Spec.Env[2].Overwrite {
		expectedKinds["SCOPE_BASE"] = "ConfigMap"
	}
	assertRuntimeDestinations(t, execution, expectedKinds)
	for _, entry := range actual.Env {
		if entry.Value != "" || entry.ValueFrom == nil {
			t.Fatal("synthetic env value is literal rather than source-backed")
		}
		var source map[string]string
		var key string
		if ref := entry.ValueFrom.ConfigMapKeyRef; ref != nil {
			source, key = readSource("ConfigMap", ref.Name, true), ref.Key
			if ref.Optional != nil && *ref.Optional {
				t.Fatal("managed env reference is unexpectedly optional")
			}
		} else if ref := entry.ValueFrom.SecretKeyRef; ref != nil {
			source, key = readSource("Secret", ref.Name, true), ref.Key
			if ref.Optional != nil && *ref.Optional {
				t.Fatal("managed env reference is unexpectedly optional")
			}
		} else {
			t.Fatal("unexpected nonlocal environment selector")
		}
		value, exists := source[key]
		if !exists || key != entry.Name {
			t.Fatal("managed env reference key is absent or differs")
		}
		values[entry.Name] = value
	}
	if !reflect.DeepEqual(values, want) {
		t.Fatal("effective same-namespace synthetic environment differs")
	}
}

func (h *liveHarness) scopeNotReady(t *testing.T, app *paasv1alpha1.Application, reason string) {
	t.Helper()
	h.poll(t, "latest-generation failure status", time.Minute, func() bool {
		var current paasv1alpha1.Application
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(app), &current) != nil || current.UID != app.UID {
			return false
		}
		c := meta.FindStatusCondition(current.Status.Conditions, "Ready")
		return c != nil && c.Status == metav1.ConditionFalse && c.Reason == reason &&
			c.ObservedGeneration == current.Generation && current.Status.ObservedGeneration == current.Generation
	})
}

func (h *liveHarness) scopeConflict(t *testing.T, namespace string) {
	t.Helper()
	app := h.scopeApp(t, scopeApplication(namespace, "scope-conflict"))
	execution := h.ready(t, app, scopeWait)
	// Learn the actual resource name from the live owned Deployment rather
	// than duplicating the controller's private UID naming algorithm.
	service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: execution.deployment.Name, Namespace: namespace},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 81}}}}
	h.scopeCreate(t, service)
	snapshot := service.DeepCopy()
	h.update(t, app, func(a *paasv1alpha1.Application) { port := int32(80); a.Spec.Port = &port })
	h.scopeNotReady(t, app, "OwnershipConflict")
	h.scopeUnchanged(t, []client.Object{snapshot})
	closure := h.scopeOwnedClosure(t, app)
	h.scopeDelete(t, app)
	h.poll(t, "conflicting Application owner cleanup without foreign-resource adoption", scopeWait, func() bool {
		for _, object := range closure {
			if !apierrors.IsNotFound(h.kube.Get(h.ctx, client.ObjectKeyFromObject(object), object.DeepCopyObject().(client.Object))) {
				return false
			}
		}
		return true
	})
	h.scopeUnchanged(t, []client.Object{snapshot})
}
