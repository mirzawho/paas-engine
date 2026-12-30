//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const systemNS = "paas-engine-system"
const serviceAccount = "paas-engine-operator"

var apps = schema.GroupVersionResource{Group: "paas.mhmirzaei.ir", Version: "v1alpha1", Resource: "applications"}

// Only the explicitly named kind fixture is eligible. No default context is used.
func actorConfig(t *testing.T, cfg *rest.Config, name string) *rest.Config {
	t.Helper()
	actor := rest.AnonymousClientConfig(cfg)
	dir := filepath.Dir(os.Getenv("KUBECONFIG"))
	actor.CertFile = filepath.Join(dir, name+".crt")
	actor.KeyFile = filepath.Join(dir, name+".key")
	return actor
}

func clients(t *testing.T) (*kubernetes.Clientset, *kubernetes.Clientset, dynamic.Interface, dynamic.Interface) {
	t.Helper()
	name := os.Getenv("PAAS_RBAC_E2E_CONTEXT")
	run, attempt := os.Getenv("GITHUB_RUN_ID"), os.Getenv("GITHUB_RUN_ATTEMPT")
	uid := os.Getenv("PAAS_RBAC_FIXTURE_UID")
	if os.Getenv("GITHUB_ACTIONS") != "true" || run == "" || attempt == "" || uid == "" || name != "kind-image-"+run+"-"+attempt || os.Getenv("KUBECONFIG") == "" {
		t.Fatal("explicit disposable image fixture context required")
	}
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: name}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	// A context name alone cannot establish that the target is disposable.
	raw, err := exec.Command("kind", "get", "kubeconfig", "--name", strings.TrimPrefix(name, "kind-")).Output()
	if err != nil {
		t.Fatal("cannot verify disposable kind cluster")
	}
	expected, err := clientcmd.RESTConfigFromKubeConfig(raw)
	if err != nil || cfg.Host != expected.Host || len(cfg.CAData) == 0 || !bytes.Equal(cfg.CAData, expected.CAData) || cfg.Insecure || cfg.Proxy != nil {
		t.Fatal("fixture API address or trust does not match the disposable cluster")
	}
	admin, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatal("create fixture client")
	}
	ns, err := admin.CoreV1().Namespaces().Get(t.Context(), systemNS, metav1.GetOptions{})
	if err != nil || string(ns.UID) != uid {
		t.Fatal("fixture namespace UID does not match the freshly provisioned cluster")
	}
	token, err := admin.CoreV1().ServiceAccounts(systemNS).CreateToken(context.Background(), serviceAccount, &authenticationv1.TokenRequest{Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: ptr(int64(600))}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal("request short-lived operator identity")
	}
	operatorConfig := rest.AnonymousClientConfig(cfg)
	operatorConfig.BearerToken = token.Status.Token
	operator, err := kubernetes.NewForConfig(operatorConfig)
	if err != nil {
		t.Fatal("create operator client")
	}
	dyn, err := dynamic.NewForConfig(operatorConfig)
	if err != nil {
		t.Fatal("create operator dynamic client")
	}
	// This fixture identity has only the provisioning permissions required by the test.
	provision := actorConfig(t, cfg, "provisioners")
	fixture, err := dynamic.NewForConfig(provision)
	if err != nil {
		t.Fatal("create fixture provisioner")
	}
	return admin, operator, dyn, fixture
}

func ptr[T any](v T) *T { return &v }

func review(t *testing.T, operator *kubernetes.Clientset, group, resource, sub, verb, namespace, name string, allowed bool) {
	t.Helper()
	err := wait.PollUntilContextTimeout(context.Background(), 200*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		result, err := operator.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{Group: group, Resource: resource, Subresource: sub, Verb: verb, Namespace: namespace, Name: name}}}, metav1.CreateOptions{})
		return err == nil && result.Status.Allowed == allowed && result.Status.EvaluationError == "", nil
	})
	if err != nil {
		t.Fatalf("authorization mismatch: %s %s/%s in %s (expected %t)", verb, resource, sub, namespace, allowed)
	}
}

func TestOperatorRBACPositive(t *testing.T) {
	admin, op, operator, provision := clients(t)
	if _, err := admin.CoreV1().Namespaces().Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "rbac-new"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal("create new project fixture")
	}
	if _, err := op.CoreV1().Pods("rbac-new").List(t.Context(), metav1.ListOptions{}); err != nil {
		t.Fatal("observe newly provisioned namespace")
	}
	for _, ns := range []string{"project-demo", "rbac-new", systemNS} {
		for _, v := range []string{"get", "list", "watch"} {
			for _, r := range []struct{ g, r string }{{"paas.mhmirzaei.ir", "applications"}, {"apps", "deployments"}, {"apps", "replicasets"}, {"", "services"}, {"", "pods"}} {
				review(t, op, r.g, r.r, "", v, ns, "", true)
			}
		}
		for _, r := range []struct{ g, r string }{{"apps", "deployments"}, {"", "services"}} {
			for _, v := range []string{"create", "delete", "patch", "update"} {
				review(t, op, r.g, r.r, "", v, ns, "", true)
			}
		}
		for _, v := range []string{"get", "patch", "update"} {
			review(t, op, apps.Group, apps.Resource, "status", v, ns, "", true)
		}
	}
	for _, v := range []string{"get", "list", "watch", "delete"} {
		review(t, op, apps.Group, "applicationcontrols", "", v, systemNS, "", true)
	}
	for _, v := range []string{"get", "create", "update"} {
		review(t, op, "coordination.k8s.io", "leases", "", v, systemNS, "", true)
	}
	review(t, op, "admissionregistration.k8s.io", "validatingwebhookconfigurations", "", "get", "", "paas-engine-webhook", true)
	if _, err := op.CoreV1().Pods("project-demo").List(context.Background(), metav1.ListOptions{}); err != nil {
		t.Fatal("operator pod observation failed")
	}
	controlName := testManagementAdmission(t, admin, provision)
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	resource := operator.Resource(controls).Namespace(systemNS)
	stored, err := resource.Get(t.Context(), controlName, metav1.GetOptions{})
	if err != nil {
		t.Fatal("operator read of control denied")
	}
	if _, err := resource.Patch(t.Context(), controlName, types.MergePatchType, []byte(`{"spec":{"intent":"stopped"}}`), metav1.PatchOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("operator could patch intent")
	}
	if _, err := resource.Create(t.Context(), stored, metav1.CreateOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("operator could create control")
	}
	if _, err := resource.Patch(t.Context(), controlName, types.MergePatchType, []byte(`{}`), metav1.PatchOptions{}, "status"); !apierrors.IsForbidden(err) {
		t.Fatal("operator could write control status")
	}
	testUserRoles(t, admin, controlName)
	testWriterAdmission(t, provision, controlName)
	testOrphanCleanup(t, admin, provision)
}

func testOrphanCleanup(t *testing.T, admin *kubernetes.Clientset, provision dynamic.Interface) {
	t.Helper()
	ctx := context.Background()
	app := createApplication(t, provision, "rbac-orphan")
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	name := api.ControlName(app.GetUID())
	control := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": name, "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": app.GetName(), "namespace": app.GetNamespace(), "uid": string(app.GetUID())}, "intent": "stopped"}}}
	if _, err := provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{}); err != nil {
		t.Fatal("provision orphan fixture control")
	}
	if err := provision.Resource(apps).Namespace("project-demo").Delete(ctx, app.GetName(), metav1.DeleteOptions{}); err != nil {
		t.Fatal("delete orphan fixture Application")
	}
	if err := wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 20*time.Second, true, func(ctx context.Context) (bool, error) {
		_, e := provision.Resource(apps).Namespace("project-demo").Get(ctx, app.GetName(), metav1.GetOptions{})
		return apierrors.IsNotFound(e), nil
	}); err != nil {
		t.Fatal("fixture Application deletion did not complete")
	}
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("PAAS_RBAC_E2E_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	token, err := admin.CoreV1().ServiceAccounts(systemNS).CreateToken(ctx, serviceAccount, &authenticationv1.TokenRequest{Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: ptr(int64(600))}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal("request operator identity")
	}
	cfg = rest.AnonymousClientConfig(cfg)
	cfg.BearerToken = token.Status.Token
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal("register fixture scheme")
	}
	op, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("create operator fixture client")
	}
	if err := controller.CleanupOrphanControl(ctx, op, op, name); err != nil {
		t.Fatal("operator verified orphan cleanup failed")
	}
	if _, err := provision.Resource(controls).Namespace(systemNS).Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("verified orphan was not deleted")
	}
}

func testManagementAdmission(t *testing.T, admin *kubernetes.Clientset, provision dynamic.Interface) string {
	t.Helper()
	ctx := context.Background()
	app := createApplication(t, provision, "rbac-admission")
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	name := api.ControlName(app.GetUID())
	control := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "ApplicationControl", "metadata": map[string]interface{}{"name": name, "namespace": systemNS}, "spec": map[string]interface{}{"applicationRef": map[string]interface{}{"name": app.GetName(), "namespace": app.GetNamespace(), "uid": string(app.GetUID())}, "intent": "stopped"}}}
	if _, err := provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{}); err != nil {
		t.Fatal("provision fixture control")
	}
	t.Log("create applications and applicationcontrols: allowed as provisioner")
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "fixture-admission-manager"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, ResourceNames: []string{name}, Verbs: []string{"get", "patch"}}}}
	if _, err := admin.RbacV1().Roles(systemNS).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		t.Fatal("create management fixture role")
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: role.Name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "Group", APIGroup: rbacv1.GroupName, Name: "paas-engine:management"}}}
	if _, err := admin.RbacV1().RoleBindings(systemNS).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
		t.Fatal("bind management fixture role")
	}
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("PAAS_RBAC_E2E_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	// Use the protected management group with a name-scoped patch grant.
	cfg = actorConfig(t, cfg, "management")
	manager, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatal("create admission fixture")
	}
	resource := manager.Resource(controls).Namespace(systemNS)
	if err := wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := resource.Get(ctx, name, metav1.GetOptions{})
		return err == nil, nil
	}); err != nil {
		t.Fatal("management read grant unavailable")
	}
	if _, err := resource.Patch(ctx, name, types.MergePatchType, []byte(`{"metadata":{"labels":{"forbidden":"yes"}}}`), metav1.PatchOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("expected admission denial: control metadata patch")
	}
	var current api.ApplicationControl
	stored, err := resource.Get(ctx, name, metav1.GetOptions{})
	if err != nil || runtime.DefaultUnstructuredConverter.FromUnstructured(stored.Object, &current) != nil || len(current.Labels) != 0 || current.Spec.Intent != api.IntentStopped {
		t.Fatal("denied patch changed control")
	}
	if _, err := resource.Patch(ctx, name, types.MergePatchType, []byte(`{"spec":{"intent":"running"}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal("management intent admission failed")
	}
	t.Log("patch applicationcontrols: metadata denied, intent allowed")
	return name
}

// Test-only ServiceAccounts provide distinct short-lived credentials for the
// RBAC boundary. Admission group enforcement is a separate concern.
func testWriterAdmission(t *testing.T, provision dynamic.Interface, controlName string) {
	t.Helper()
	ctx := t.Context()
	app := createApplication(t, provision, "rbac-writer")
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("PAAS_RBAC_E2E_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	cfg = actorConfig(t, cfg, "configuration-writers")
	writer, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatal("create writer fixture")
	}
	if _, err := writer.Resource(apps).Namespace(app.GetNamespace()).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"nginx:edited"}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal("writer configuration patch denied")
	}
	t.Log("patch applications: allowed configuration change")
	candidate := app.DeepCopy()
	candidate.SetName("fixture-writer-create")
	candidate.SetUID("")
	candidate.SetResourceVersion("")
	candidate.SetManagedFields(nil)
	if _, err := writer.Resource(apps).Namespace(app.GetNamespace()).Create(ctx, candidate, metav1.CreateOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("writer could create application")
	}
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	if _, err := writer.Resource(controls).Namespace(systemNS).Get(ctx, controlName, metav1.GetOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("configuration group could read control")
	}
}

func testUserRoles(t *testing.T, admin *kubernetes.Clientset, controlName string) {
	t.Helper()
	ctx := context.Background()
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("PAAS_RBAC_E2E_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	for _, identity := range []struct {
		name, namespace string
		rules           []rbacv1.PolicyRule
	}{
		{"fixture-writer", "project-demo", []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applications"}, Verbs: []string{"get", "patch"}}}},
		{"fixture-manager", systemNS, []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, ResourceNames: []string{controlName}, Verbs: []string{"get", "patch"}}}},
		{"fixture-provisioner", "project-demo", []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applications"}, Verbs: []string{"create", "get"}}}},
	} {
		_, err := admin.CoreV1().ServiceAccounts(identity.namespace).Create(ctx, &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: identity.name}}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal("create fixture identity")
		}
		_, err = admin.RbacV1().Roles(identity.namespace).Create(ctx, &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: identity.name}, Rules: identity.rules}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal("create fixture role")
		}
		_, err = admin.RbacV1().RoleBindings(identity.namespace).Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: identity.name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: identity.name}, Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Name: identity.name, Namespace: identity.namespace}}}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal("bind fixture identity")
		}
		if identity.name == "fixture-provisioner" {
			_, err = admin.RbacV1().Roles(systemNS).Create(ctx, &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: identity.name}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{"applicationcontrols"}, Verbs: []string{"create", "get"}}}}, metav1.CreateOptions{})
			if err != nil {
				t.Fatal("create control provisioner role")
			}
			_, err = admin.RbacV1().RoleBindings(systemNS).Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: identity.name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: identity.name}, Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Name: identity.name, Namespace: identity.namespace}}}, metav1.CreateOptions{})
			if err != nil {
				t.Fatal("bind control provisioner")
			}
		}
		token, err := admin.CoreV1().ServiceAccounts(identity.namespace).CreateToken(ctx, identity.name, &authenticationv1.TokenRequest{Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: ptr(int64(600))}}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal("request fixture identity token")
		}
		userConfig := rest.AnonymousClientConfig(cfg)
		userConfig.BearerToken = token.Status.Token
		user, err := kubernetes.NewForConfig(userConfig)
		if err != nil {
			t.Fatal("create fixture identity client")
		}
		switch identity.name {
		case "fixture-writer":
			review(t, user, apps.Group, apps.Resource, "", "get", identity.namespace, "", true)
			review(t, user, apps.Group, "applicationcontrols", "", "get", systemNS, controlName, false)
			review(t, user, apps.Group, "applicationcontrols", "", "patch", systemNS, controlName, false)
			writer, err := dynamic.NewForConfig(userConfig)
			if err != nil {
				t.Fatal("create writer client")
			}
			controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
			if _, err := writer.Resource(controls).Namespace(systemNS).Get(ctx, controlName, metav1.GetOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("writer could read protected control")
			}
			if _, err := writer.Resource(controls).Namespace(systemNS).Patch(ctx, controlName, types.MergePatchType, []byte(`{"spec":{"intent":"stopped"}}`), metav1.PatchOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("writer could patch protected control")
			}
			app, err := writer.Resource(apps).Namespace("project-demo").Get(ctx, "rbac-admission", metav1.GetOptions{})
			if err != nil {
				t.Fatal("read application as writer")
			}
			if _, err := writer.Resource(apps).Namespace("project-demo").Update(ctx, app, metav1.UpdateOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("writer could replace Application")
			}
			if err := writer.Resource(apps).Namespace("project-demo").Delete(ctx, app.GetName(), metav1.DeleteOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("writer could delete Application")
			}
			if _, err := writer.Resource(apps).Namespace("project-demo").Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"status":{"observedGeneration":1}}`), metav1.PatchOptions{}, "status"); !apierrors.IsForbidden(err) {
				t.Fatal("writer could patch status")
			}
			if _, err := user.AppsV1().Deployments("project-demo").Patch(ctx, "rbac-owned", types.MergePatchType, []byte(`{}`), metav1.PatchOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("writer could patch workload")
			}
			review(t, user, apps.Group, apps.Resource, "", "patch", identity.namespace, "", true)
			for _, c := range []struct{ g, r, sub, v string }{{apps.Group, apps.Resource, "", "create"}, {apps.Group, apps.Resource, "", "delete"}, {apps.Group, apps.Resource, "status", "patch"}, {apps.Group, "applicationcontrols", "", "patch"}, {"apps", "deployments", "", "patch"}, {apps.Group, apps.Resource, "", "update"}} {
				review(t, user, c.g, c.r, c.sub, c.v, identity.namespace, "", false)
			}
		case "fixture-manager":
			review(t, user, apps.Group, "applicationcontrols", "", "get", systemNS, controlName, true)
			manager, err := dynamic.NewForConfig(userConfig)
			if err != nil {
				t.Fatal("create manager client")
			}
			controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
			protected := manager.Resource(controls).Namespace(systemNS)
			obj, err := protected.Get(ctx, controlName, metav1.GetOptions{})
			if err != nil {
				t.Fatal("management read denied")
			}
			if _, err := protected.Get(ctx, "other-control", metav1.GetOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("management could read unrelated control")
			}
			if err := protected.Delete(ctx, controlName, metav1.DeleteOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("management could delete control")
			}
			if _, err := protected.Create(ctx, obj, metav1.CreateOptions{}); !apierrors.IsForbidden(err) {
				t.Fatal("management could create control")
			}
			review(t, user, apps.Group, "applicationcontrols", "", "patch", identity.namespace, controlName, true)
			for _, c := range []struct{ v, name string }{{"create", ""}, {"delete", controlName}, {"get", "other-control"}, {"patch", "other-control"}} {
				review(t, user, apps.Group, "applicationcontrols", "", c.v, identity.namespace, c.name, false)
			}
		case "fixture-provisioner":
			review(t, user, apps.Group, apps.Resource, "", "create", identity.namespace, "", true)
			review(t, user, apps.Group, "applicationcontrols", "", "create", systemNS, "", true)
			review(t, user, apps.Group, apps.Resource, "", "patch", identity.namespace, "", false)
		}
	}
}

func TestOperatorRBACNegative(t *testing.T) {
	admin, op, dyn, provision := clients(t)
	createApplication(t, provision, "rbac-status")
	for _, c := range []struct{ g, r, sub, v, ns, name string }{
		{"", "namespaces", "", "create", "", ""}, {apps.Group, apps.Resource, "finalizers", "update", "project-demo", "rbac-owner"}, {apps.Group, "applicationcontrols", "", "update", systemNS, ""}, {"", "secrets", "", "get", "project-demo", "unrelated"}, {"", "nodes", "", "list", "", ""}, {"", "persistentvolumes", "", "list", "", ""}, {"", "pods", "", "create", "project-demo", ""},
		{"rbac.authorization.k8s.io", "clusterroles", "", "create", "", ""}, {"rbac.authorization.k8s.io", "roles", "", "escalate", systemNS, ""}, {"", "users", "", "impersonate", "", ""},
		{apps.Group, apps.Resource, "", "patch", "project-demo", ""}, {apps.Group, apps.Resource, "", "create", "project-demo", ""}, {apps.Group, apps.Resource, "", "delete", "project-demo", ""},
		{apps.Group, "applicationcontrols", "", "create", systemNS, ""}, {apps.Group, "applicationcontrols", "", "patch", systemNS, ""}, {apps.Group, "applicationcontrols", "status", "update", systemNS, ""}, {apps.Group, "applicationcontrols", "", "get", "project-demo", ""},
		{"coordination.k8s.io", "leases", "", "create", "project-demo", ""}, {"admissionregistration.k8s.io", "validatingwebhookconfigurations", "", "get", "", "unrelated"},
	} {
		review(t, op, c.g, c.r, c.sub, c.v, c.ns, c.name, false)
	}
	_, err := op.CoreV1().Secrets("project-demo").Get(context.Background(), "unrelated", metav1.GetOptions{})
	if !apierrors.IsForbidden(err) {
		t.Fatal("expected Forbidden: get secrets")
	}
	t.Log("get secrets: Forbidden")
	if _, err := op.CoreV1().Namespaces().Create(context.Background(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "rbac-forbidden"}}, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}); !apierrors.IsForbidden(err) {
		t.Fatal("expected Forbidden: create namespaces")
	}
	if _, err := op.CoreV1().Nodes().List(context.Background(), metav1.ListOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("expected Forbidden: list nodes")
	}
	if _, err := op.CoreV1().PersistentVolumes().List(context.Background(), metav1.ListOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("expected Forbidden: list persistentvolumes")
	}
	if _, err := op.RbacV1().Roles(systemNS).Create(context.Background(), &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "rbac-forbidden"}}, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}); !apierrors.IsForbidden(err) {
		t.Fatal("expected Forbidden: create roles")
	}
	if _, err := dyn.Resource(apps).Namespace("project-demo").Patch(context.Background(), "rbac-status", types.MergePatchType, []byte(`{"spec":{"image":"example.invalid/denied"}}`), metav1.PatchOptions{}); !apierrors.IsForbidden(err) {
		t.Fatal("expected Forbidden: patch applications")
	}
	ctx := context.Background()
	role, err := admin.RbacV1().ClusterRoles().Get(ctx, serviceAccount, metav1.GetOptions{})
	if err != nil {
		t.Fatal("read fixture role")
	}
	original := role.DeepCopy()
	t.Cleanup(func() {
		current, e := admin.RbacV1().ClusterRoles().Get(ctx, serviceAccount, metav1.GetOptions{})
		if e != nil {
			t.Error("read role for restoration")
			return
		}
		current.Rules = original.Rules
		if _, e = admin.RbacV1().ClusterRoles().Update(ctx, current, metav1.UpdateOptions{}); e != nil {
			t.Error("restore fixture role")
		}
	})
	for i := range role.Rules {
		if len(role.Rules[i].Resources) == 1 && role.Rules[i].Resources[0] == "applications/status" {
			role.Rules[i].Verbs = []string{"get", "update"}
		}
	}
	if _, err = admin.RbacV1().ClusterRoles().Update(ctx, role, metav1.UpdateOptions{}); err != nil {
		t.Fatal("remove fixture status patch permission")
	}
	check := func(wantForbidden bool) error {
		_, e := dyn.Resource(apps).Namespace("project-demo").Patch(ctx, "rbac-status", types.MergePatchType, []byte(`{"status":{"observedGeneration":1}}`), metav1.PatchOptions{}, "status")
		if wantForbidden && apierrors.IsForbidden(e) || !wantForbidden && e == nil {
			return nil
		}
		return errRetry
	}
	if err = wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 20*time.Second, true, func(context.Context) (bool, error) { return check(true) == nil, nil }); err != nil {
		t.Fatal("expected Forbidden: patch applications/status")
	}
	t.Log("patch applications/status: Forbidden after grant removal")
	current, err := admin.RbacV1().ClusterRoles().Get(ctx, serviceAccount, metav1.GetOptions{})
	if err != nil {
		t.Fatal("read fixture role")
	}
	current.Rules = original.Rules
	if _, err = admin.RbacV1().ClusterRoles().Update(ctx, current, metav1.UpdateOptions{}); err != nil {
		t.Fatal("restore fixture role")
	}
	if err = wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 20*time.Second, true, func(context.Context) (bool, error) { return check(false) == nil, nil }); err != nil {
		t.Fatal("status permission did not recover")
	}
	t.Log("patch applications/status: allowed after restoration")
}

var errRetry = &retryError{}

type retryError struct{}

func (*retryError) Error() string { return "retry" }

func createApplication(t *testing.T, provision dynamic.Interface, name string) *unstructured.Unstructured {
	return createApplicationIn(t, provision, name, "project-demo")
}
func createApplicationIn(t *testing.T, provision dynamic.Interface, name, ns string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "metadata": map[string]interface{}{"name": name, "namespace": ns}, "spec": map[string]interface{}{"image": "nginx", "resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "100m", "memory": "64Mi"}, "limits": map[string]interface{}{"cpu": "250m", "memory": "128Mi"}}}}}
	app, err := provision.Resource(apps).Namespace(ns).Create(context.Background(), obj, metav1.CreateOptions{})
	if err != nil {
		t.Fatal("provision fixture Application")
	}
	return app
}

func TestOwnerReferenceAuthorization(t *testing.T) {
	admin, op, dyn, provision := clients(t)
	// The separately selected test also works without relying on test order.
	if _, err := admin.CoreV1().Namespaces().Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "rbac-new"}}, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		t.Fatal("create namespace fixture")
	}
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "new-project-provisioner"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{apps.Resource}, Verbs: []string{"create", "get", "delete"}}}}
	if _, err := admin.RbacV1().Roles("rbac-new").Create(t.Context(), role, metav1.CreateOptions{}); err != nil {
		t.Fatal("create new project role")
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: role.Name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "Group", APIGroup: rbacv1.GroupName, Name: "paas-engine:provisioners"}}}
	if _, err := admin.RbacV1().RoleBindings("rbac-new").Create(t.Context(), binding, metav1.CreateOptions{}); err != nil {
		t.Fatal("bind new project provisioner")
	}
	if err := wait.PollUntilContextTimeout(t.Context(), 200*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := provision.Resource(apps).Namespace("rbac-new").Get(ctx, "rbac-owner", metav1.GetOptions{})
		return apierrors.IsNotFound(err), nil
	}); err != nil {
		t.Fatal("new project provisioner grant missing")
	}
	ctx := context.Background()
	for _, ns := range []string{"project-demo", "rbac-new"} {
		t.Run(ns, func(t *testing.T) {
			app := createApplicationIn(t, provision, "rbac-owner", ns)
			ref := metav1.OwnerReference{APIVersion: "paas.mhmirzaei.ir/v1alpha1", Kind: "Application", Name: app.GetName(), UID: app.GetUID(), Controller: ptr(true), BlockOwnerDeletion: ptr(false)}
			dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "rbac-owned", Namespace: ns, OwnerReferences: []metav1.OwnerReference{ref}}, Spec: appsv1.DeploymentSpec{Replicas: ptr(int32(0)), Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "rbac-owned"}}, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "rbac-owned"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "test", Image: "example.invalid/test"}}}}}}
			blocking := dep.DeepCopy()
			blocking.Name = "rbac-blocking"
			blocking.OwnerReferences[0].BlockOwnerDeletion = ptr(true)
			if _, err := op.AppsV1().Deployments(ns).Create(ctx, blocking, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}); !apierrors.IsForbidden(err) {
				t.Fatal("expected Forbidden: blocking owner-reference create")
			}
			t.Log("create deployments with blocking owner: Forbidden")
			if _, err := op.AppsV1().Deployments(ns).Create(ctx, dep, metav1.CreateOptions{}); err != nil {
				t.Fatal("operator owner-reference create denied")
			}
			t.Log("create deployments with nonblocking owner: allowed")
			if err := op.AppsV1().Deployments(ns).Delete(ctx, dep.Name, metav1.DeleteOptions{}); err != nil {
				t.Fatal("operator owned deployment delete denied")
			}
			if _, err := dyn.Resource(apps).Namespace(ns).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"status":{"observedGeneration":1}}`), metav1.PatchOptions{}, "status"); err != nil {
				t.Fatal("operator status patch denied")
			}
			svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "rbac-owned", Namespace: ns, OwnerReferences: []metav1.OwnerReference{ref}}, Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}}}
			if _, err := op.CoreV1().Services(ns).Create(ctx, svc, metav1.CreateOptions{}); err != nil {
				t.Fatal("operator service create denied")
			}
			if err := op.CoreV1().Services(ns).Delete(ctx, svc.Name, metav1.DeleteOptions{}); err != nil {
				t.Fatal("operator service delete denied")
			}
		})
	}
	lease, err := op.CoordinationV1().Leases(systemNS).Create(ctx, &coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: "rbac-fixture"}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal("operator lease create denied")
	}
	lease.Spec.HolderIdentity = ptr("fixture")
	if _, err = op.CoordinationV1().Leases(systemNS).Update(ctx, lease, metav1.UpdateOptions{}); err != nil {
		t.Fatal("operator lease update denied")
	}
	if _, err = op.CoordinationV1().Leases(systemNS).Get(ctx, lease.Name, metav1.GetOptions{}); err != nil {
		t.Fatal("operator lease get denied")
	}
}
