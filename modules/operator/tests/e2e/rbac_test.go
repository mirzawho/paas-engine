//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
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

func fixtureConfig(t *testing.T) *rest.Config {
	t.Helper()
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("PAAS_RBAC_E2E_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	return cfg
}

func fixtureUser(t *testing.T, name string) dynamic.Interface {
	t.Helper()
	user, err := dynamic.NewForConfig(actorConfig(t, fixtureConfig(t), name))
	if err != nil {
		t.Fatal("create scoped fixture client")
	}
	return user
}

func clients(t *testing.T) (*kubernetes.Clientset, *kubernetes.Clientset, dynamic.Interface, dynamic.Interface) {
	t.Helper()
	name := os.Getenv("PAAS_RBAC_E2E_CONTEXT")
	run, attempt := os.Getenv("GITHUB_RUN_ID"), os.Getenv("GITHUB_RUN_ATTEMPT")
	uid := os.Getenv("PAAS_RBAC_FIXTURE_UID")
	deploymentFixture(t)
	if os.Getenv("GITHUB_ACTIONS") != "true" || run == "" || attempt == "" || uid == "" || name != "kind-image-"+run+"-"+attempt || os.Getenv("KUBECONFIG") == "" {
		t.Fatal("explicit disposable image fixture context required")
	}
	cfg := fixtureConfig(t)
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
	return admin, operator, dyn, fixtureUser(t, "writer")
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
	admin, op, operator, writer := clients(t)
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
	for _, v := range []string{"get", "create", "update"} {
		review(t, op, "coordination.k8s.io", "leases", "", v, systemNS, "", true)
	}
	review(t, op, "admissionregistration.k8s.io", "validatingwebhookconfigurations", "", "get", "", "paas-engine-webhook", true)
	if _, err := op.AdmissionregistrationV1().ValidatingWebhookConfigurations().Get(t.Context(), "paas-engine-webhook", metav1.GetOptions{}); err != nil {
		t.Fatal("named registration read denied")
	}
	if _, err := op.CoreV1().Pods("project-demo").List(context.Background(), metav1.ListOptions{}); err != nil {
		t.Fatal("operator pod observation failed")
	}
	verifyObservation(t, operator, apps, "project-demo")
	checkApplicationAccess(t, writer)
}

func checkApplicationAccess(t *testing.T, writer dynamic.Interface) {
	t.Helper()
	ctx := t.Context()
	const ns = "project-demo"
	const name = "rbac-admission"
	resource := writer.Resource(apps).Namespace(ns)
	reader := fixtureUser(t, "reader")
	scaler := fixtureUser(t, "scaler")
	view := reader.Resource(apps).Namespace(ns)
	scale := scaler.Resource(apps).Namespace(ns)
	app := createApplicationIn(t, writer, name, ns, map[string]any{"replicas": int64(0)})
	waitLifecycle(t, resource, app, "False", "True")
	app, err := resource.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	verifyObservation(t, reader, apps, ns)
	if _, err := view.Get(ctx, name, metav1.GetOptions{}); err != nil {
		t.Fatal("reader could not inspect the Application", err)
	}
	app.SetLabels(map[string]string{"example.test/owner": "fixture"})
	app.SetAnnotations(map[string]string{"example.test/note": "ordinary update"})
	app, err = resource.Update(ctx, app, metav1.UpdateOptions{})
	if err != nil || app.GetLabels()["example.test/owner"] != "fixture" || app.GetAnnotations()["example.test/note"] != "ordinary update" {
		t.Fatal("ordinary metadata update failed", err)
	}
	app = patchConfiguration(t, resource, app, `{"spec":{"image":"nginx:stable"}}`)
	waitLifecycle(t, resource, app, "False", "True")
	denied := func(operation string, err error) {
		t.Helper()
		if !apierrors.IsForbidden(err) {
			t.Fatalf("%s: expected Kubernetes Forbidden, got %v", operation, err)
		}
	}
	for actor, user := range map[string]dynamic.Interface{"reader": reader, "scaler": scaler, "writer": writer} {
		objects := user.Resource(apps).Namespace(ns)
		_, err := objects.Patch(ctx, name, types.MergePatchType, []byte(`{"status":{"replicas":1}}`), metav1.PatchOptions{}, "status")
		denied(actor+" patch status", err)
		_, err = user.Resource(schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}).Namespace(ns).Patch(ctx, "fixture", types.MergePatchType, []byte(`{}`), metav1.PatchOptions{})
		denied(actor+" patch Deployment", err)
		_, err = user.Resource(apps).Namespace("rbac-new").Get(ctx, name, metav1.GetOptions{})
		denied(actor+" read other namespace", err)
		_, err = user.Resource(apps).Namespace("rbac-new").Patch(ctx, name, types.MergePatchType, []byte(`{}`), metav1.PatchOptions{})
		denied(actor+" patch other namespace", err)
		if actor == "writer" {
			continue
		}
		candidate := applicationManifest("forbidden-create", ns, nil)
		_, err = objects.Create(ctx, candidate, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})
		denied(actor+" create", err)
		_, err = objects.Update(ctx, app.DeepCopy(), metav1.UpdateOptions{DryRun: []string{metav1.DryRunAll}})
		denied(actor+" update", err)
		_, err = objects.Patch(ctx, name, types.MergePatchType, []byte(`{"spec":{"image":"nginx:denied"}}`), metav1.PatchOptions{})
		denied(actor+" patch image", err)
		denied(actor+" delete", objects.Delete(ctx, name, metav1.DeleteOptions{DryRun: []string{metav1.DryRunAll}}))
	}
	_, err = view.Patch(ctx, name, types.MergePatchType, []byte(`{"spec":{"replicas":1}}`), metav1.PatchOptions{}, "scale")
	denied("reader scale", err)
	_, err = resource.Patch(ctx, name, types.MergePatchType, []byte(`{"spec":{"replicas":1}}`), metav1.PatchOptions{}, "scale")
	denied("writer scale without subresource grant", err)
	_, err = scaler.Resource(apps).Namespace("rbac-new").Patch(ctx, name, types.MergePatchType, []byte(`{"spec":{"replicas":1}}`), metav1.PatchOptions{}, "scale")
	denied("scaler cross-namespace scale", err)
	stored, err := view.Get(ctx, name, metav1.GetOptions{})
	if err != nil || stored.GetUID() != app.GetUID() || stored.GetGeneration() != app.GetGeneration() || !reflect.DeepEqual(stored.Object["spec"], app.Object["spec"]) {
		t.Fatal("forbidden writes changed the Application", err)
	}
	current, err := scale.Get(ctx, name, metav1.GetOptions{}, "scale")
	if err != nil {
		t.Fatal("scaler could not get Scale", err)
	}
	if err := unstructured.SetNestedField(current.Object, int64(1), "spec", "replicas"); err != nil {
		t.Fatal(err)
	}
	if _, err := scale.Update(ctx, current, metav1.UpdateOptions{}, "scale"); err != nil {
		t.Fatal("scale-only update failed", err)
	}
	app, err = view.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitLifecycle(t, view, app, "True", "False")
	app = scaleApplication(t, resource, app, 0)
	waitLifecycle(t, view, app, "False", "True")
	uid := app.GetUID()
	if err := resource.Delete(ctx, name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal("scoped delete failed", err)
	}
	t.Log("ordinary Application CRUD, reader, scale-only, denied workload/status and cross-namespace requests verified")
}

func TestOperatorRBACNegative(t *testing.T) {
	admin, op, dyn, writer := clients(t)
	createApplicationIn(t, writer, "rbac-status", "project-demo", map[string]any{"replicas": int64(0)})
	for _, c := range []struct{ g, r, sub, v, ns, name string }{
		{"", "namespaces", "", "create", "", ""}, {apps.Group, apps.Resource, "finalizers", "update", "project-demo", "rbac-owner"}, {"", "secrets", "", "get", "project-demo", "unrelated"}, {"", "nodes", "", "list", "", ""}, {"", "persistentvolumes", "", "list", "", ""}, {"", "pods", "", "create", "project-demo", ""},
		{"rbac.authorization.k8s.io", "clusterroles", "", "create", "", ""}, {"rbac.authorization.k8s.io", "roles", "", "escalate", systemNS, ""}, {"", "users", "", "impersonate", "", ""},
		{apps.Group, apps.Resource, "", "patch", "project-demo", ""}, {apps.Group, apps.Resource, "", "create", "project-demo", ""}, {apps.Group, apps.Resource, "", "delete", "project-demo", ""},
		{apps.Group, apps.Resource, "", "update", "project-demo", ""}, {apps.Group, apps.Resource, "scale", "get", "project-demo", ""}, {apps.Group, apps.Resource, "scale", "patch", "project-demo", ""}, {apps.Group, apps.Resource, "scale", "update", "project-demo", ""},
		{"", "pods", "", "delete", "project-demo", ""}, {"apps", "replicasets", "", "update", "project-demo", ""}, {"", "secrets", "", "list", "project-demo", ""}, {"", "secrets", "", "watch", "project-demo", ""}, {"rbac.authorization.k8s.io", "rolebindings", "", "create", "project-demo", ""},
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

func applicationManifest(name, ns string, fields map[string]any) *unstructured.Unstructured {
	spec := map[string]any{
		"image": "nginx",
		"resources": map[string]any{
			"requests": map[string]any{"cpu": "100m", "memory": "64Mi"},
			"limits":   map[string]any{"cpu": "250m", "memory": "128Mi"},
		},
	}
	for key, value := range fields {
		spec[key] = value
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": apps.Group + "/" + apps.Version,
		"kind":       "Application",
		"metadata":   map[string]any{"name": name, "namespace": ns},
		"spec":       spec,
	}}
}

func createApplication(t *testing.T, writer dynamic.Interface, name string) *unstructured.Unstructured {
	t.Helper()
	return createApplicationIn(t, writer, name, "project-demo", nil)
}

func createApplicationIn(t *testing.T, writer dynamic.Interface, name, ns string, fields map[string]any) *unstructured.Unstructured {
	t.Helper()
	app, err := writer.Resource(apps).Namespace(ns).Create(t.Context(), applicationManifest(name, ns, fields), metav1.CreateOptions{FieldValidation: metav1.FieldValidationStrict})
	if err != nil {
		t.Fatal("create fixture Application", err)
	}
	return app
}

func grantProject(t *testing.T, admin *kubernetes.Clientset, writer dynamic.Interface, ns string) {
	t.Helper()
	ctx := t.Context()
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "fixture-writer"}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{apps.Group}, Resources: []string{apps.Resource}, Verbs: []string{"create", "get", "patch", "update", "delete"}}}}
	if _, err := admin.RbacV1().Roles(ns).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		t.Fatal("create project role", err)
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: role.Name}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "User", APIGroup: rbacv1.GroupName, Name: "fixture-writer"}}}
	if _, err := admin.RbacV1().RoleBindings(ns).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
		t.Fatal("bind project writer", err)
	}
	if err := wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, 15*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := writer.Resource(apps).Namespace(ns).Get(ctx, "fixture-grant-check", metav1.GetOptions{})
		return apierrors.IsNotFound(err), nil
	}); err != nil {
		t.Fatal("project writer grant missing")
	}
}

func verifyObservation(t *testing.T, dyn dynamic.Interface, gvr schema.GroupVersionResource, ns string) {
	t.Helper()
	client := dyn.Resource(gvr).Namespace(ns)
	list, err := client.List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list %s denied", gvr.Resource)
	}
	watch, err := client.Watch(t.Context(), metav1.ListOptions{ResourceVersion: list.GetResourceVersion()})
	if err != nil {
		t.Fatalf("watch %s denied", gvr.Resource)
	}
	watch.Stop()
}

func TestOwnerReferenceAuthorization(t *testing.T) {
	admin, op, dyn, writer := clients(t)
	// The separately selected test also works without relying on test order.
	if _, err := admin.CoreV1().Namespaces().Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "rbac-new"}}, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		t.Fatal("create namespace fixture")
	}
	grantProject(t, admin, writer, "rbac-new")
	ctx := context.Background()
	for _, ns := range []string{"project-demo", "rbac-new"} {
		t.Run(ns, func(t *testing.T) {
			app := createApplicationIn(t, writer, "rbac-owner", ns, map[string]any{"replicas": int64(0)})
			ref := metav1.OwnerReference{APIVersion: "paas.mhmirzaei.ir/v1alpha1", Kind: "Application", Name: app.GetName(), UID: app.GetUID(), Controller: ptr(true), BlockOwnerDeletion: ptr(false)}
			dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "rbac-owned", Namespace: ns, OwnerReferences: []metav1.OwnerReference{ref}}, Spec: appsv1.DeploymentSpec{Replicas: ptr(int32(0)), Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "rbac-owned"}}, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "rbac-owned"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "test", Image: "example.invalid/test"}}}}}}
			// Verify actual authorization independently of which admission plugins
			// the disposable server enables. The installed profile never requests a
			// blocking owner reference and does not have finalizer permission.
			review(t, op, apps.Group, apps.Resource, "finalizers", "update", ns, app.GetName(), false)
			t.Log("update applications/finalizers: denied")
			blocking := dep.DeepCopy()
			blocking.Name = "rbac-blocking"
			blocking.OwnerReferences[0].BlockOwnerDeletion = ptr(true)
			probe, err := op.AppsV1().Deployments(ns).Create(ctx, blocking, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})
			switch {
			case apierrors.IsForbidden(err):
				t.Log("create deployments with blocking owner: Forbidden")
			case err == nil && len(probe.OwnerReferences) == 1 && probe.OwnerReferences[0].BlockOwnerDeletion != nil && *probe.OwnerReferences[0].BlockOwnerDeletion:
				t.Log("create deployments with blocking owner: allowed by disposable admission on dry run")
			case err == nil:
				t.Log("create deployments with blocking owner: altered by disposable admission on dry run")
			default:
				t.Fatalf("blocking owner-reference dry run returned unexpected API result: %s", apierrors.ReasonForError(err))
			}
			created, err := op.AppsV1().Deployments(ns).Create(ctx, dep, metav1.CreateOptions{})
			if err != nil {
				t.Fatalf("operator owner-reference create: %s", apierrors.ReasonForError(err))
			}
			if !reflect.DeepEqual(created.OwnerReferences, []metav1.OwnerReference{ref}) {
				t.Fatal("stored Deployment reference must be the nonblocking Application controller")
			}
			t.Log("create deployments with nonblocking owner: allowed")
			deployments := op.AppsV1().Deployments(ns)
			changed, err := deployments.Patch(ctx, dep.Name, types.MergePatchType, []byte(`{"metadata":{"annotations":{"fixture":"patched"}}}`), metav1.PatchOptions{})
			if err != nil || changed.Annotations["fixture"] != "patched" {
				t.Fatal("operator deployment patch failed")
			}
			changed.Annotations["fixture"] = "updated"
			if _, err := deployments.Update(ctx, changed, metav1.UpdateOptions{}); err != nil {
				t.Fatal("operator deployment update failed")
			}
			if err := op.AppsV1().Deployments(ns).Delete(ctx, dep.Name, metav1.DeleteOptions{}); err != nil {
				t.Fatal("operator owned deployment delete denied")
			}
			if _, err := dyn.Resource(apps).Namespace(ns).Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"status":{"observedGeneration":1}}`), metav1.PatchOptions{}, "status"); err != nil {
				t.Fatal("operator status patch denied")
			}
			resource := dyn.Resource(apps).Namespace(ns)
			// The live manager can publish its own stopped observation
			// between the authorized read and write. Retry only a confirmed
			// version conflict, with a new read of the same instance.
			if err := wait.PollUntilContextTimeout(t.Context(), 100*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
				status, err := resource.Get(ctx, app.GetName(), metav1.GetOptions{}, "status")
				if err != nil {
					return false, err
				}
				if status.GetUID() != app.GetUID() || status.GetGeneration() != app.GetGeneration() {
					return false, fmt.Errorf("application changed during status authorization check")
				}
				_, err = resource.UpdateStatus(ctx, status, metav1.UpdateOptions{})
				if apierrors.IsConflict(err) {
					return false, nil
				}
				return err == nil, err
			}); err != nil {
				t.Fatalf("operator status read/update: %s", apierrors.ReasonForError(err))
			}
			t.Log("operator status read and update authorized")
			for _, gvr := range []schema.GroupVersionResource{apps, {Version: "v1", Resource: "pods"}, {Version: "v1", Resource: "services"}, {Group: "apps", Version: "v1", Resource: "deployments"}, {Group: "apps", Version: "v1", Resource: "replicasets"}} {
				verifyObservation(t, dyn, gvr, ns)
			}
			svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "rbac-owned", Namespace: ns, OwnerReferences: []metav1.OwnerReference{ref}}, Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}}}
			createdService, err := op.CoreV1().Services(ns).Create(ctx, svc, metav1.CreateOptions{})
			if err != nil {
				t.Fatalf("operator service creation: %s", apierrors.ReasonForError(err))
			}
			if !reflect.DeepEqual(createdService.OwnerReferences, []metav1.OwnerReference{ref}) {
				t.Fatal("stored Service reference must be the nonblocking Application controller")
			}
			services := op.CoreV1().Services(ns)
			updated, err := services.Patch(ctx, svc.Name, types.MergePatchType, []byte(`{"metadata":{"annotations":{"fixture":"patched"}}}`), metav1.PatchOptions{})
			if err != nil || updated.Annotations["fixture"] != "patched" {
				t.Fatal("operator service patch failed")
			}
			updated.Annotations["fixture"] = "updated"
			if _, err := services.Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
				t.Fatal("operator service update failed")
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
