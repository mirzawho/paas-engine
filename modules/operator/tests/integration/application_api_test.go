package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
	kjson "sigs.k8s.io/json"
	"sigs.k8s.io/yaml"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
)

const systemNamespace = "paas-engine-system"

// This test-only admission boundary checks what survived API-server decoding.
// Production authorization and semantic validation are separate from this fixture.
func checkBaseline(req admission.Request) string {
	var obj any
	switch req.Kind.Kind {
	case "Application":
		obj = &api.Application{}
	case "ApplicationControl":
		obj = &api.ApplicationControl{}
	default:
		return "unknown kind"
	}
	if problems, err := kjson.UnmarshalStrict(req.Object.Raw, obj); err != nil || len(problems) != 0 {
		return "unknown field at admission"
	}
	var raw struct {
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(req.Object.Raw, &raw); err != nil {
		return "invalid spec"
	}
	for _, name := range []string{"port", "replicas"} {
		if string(raw.Spec[name]) == "null" {
			return "explicit null " + name + " at admission"
		}
	}
	return ""
}

func TestApplicationAPI(t *testing.T) {
	env, cfg, kube := startAPI(t, "../../config/crd/bases")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c, err := client.NewWithWatch(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{"project-demo", "other", systemNamespace} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise the installed structural schema before installing the test
	// webhook. These rejections must come from the CRD's own CEL rule.
	probe := &api.HTTPPathProbe{Path: "/health"}
	for _, input := range []*api.ProbeSpec{{Startup: probe}, {Readiness: probe}, {}} {
		candidate := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "probe-cel", Namespace: "project-demo"}, Spec: api.ApplicationSpec{
			Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"}}, Probe: input,
		}}
		if err := c.Create(ctx, candidate); !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), "probe requires port") {
			t.Fatalf("expected CEL rejection without port: %v", err)
		}
		port := int32(80)
		candidate.Spec.Port = &port
		if err := c.Create(ctx, candidate); err != nil {
			t.Fatal(err)
		}
		candidate.Spec.Port = nil
		if err := c.Update(ctx, candidate); !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), "probe requires port") {
			t.Fatalf("expected CEL rejection on port removal: %v", err)
		}
		if err := c.Delete(ctx, candidate); err != nil {
			t.Fatal(err)
		}
	}
	installAdmission(t, cfg, []string{"applications", "applicationcontrols"}, checkBaseline)
	data, err := os.ReadFile("../../config/samples/application_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var app api.Application
	if err := yaml.UnmarshalStrict(data, &app); err != nil {
		t.Fatal(err)
	}
	if app.Spec.Replicas != nil || app.Spec.Port != nil || app.Spec.Image != "nginx" || app.GroupVersionKind() != api.GroupVersion.WithKind("Application") {
		t.Fatal("unexpected baseline sample")
	}
	other := app.DeepCopy()
	other.Namespace = "other"
	for _, obj := range []*api.Application{&app, other} {
		if err := c.Create(ctx, obj); err != nil {
			t.Fatal(err)
		}
	}
	if app.UID == other.UID || app.UID == "" || app.Generation != 1 {
		t.Fatal("missing or reused identity")
	}
	var list api.ApplicationList
	if err := c.List(ctx, &list, client.InNamespace(app.Namespace)); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].UID != app.UID || list.Items[0].Spec.Port != nil || list.Items[0].Spec.Replicas != nil {
		t.Fatal("namespace or omitted fields lost")
	}
	stream, err := c.Watch(ctx, &api.ApplicationList{}, client.InNamespace(app.Namespace), &client.ListOptions{Raw: &metav1.ListOptions{ResourceVersion: list.ResourceVersion}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Stop()
	port := int32(80)
	app.Spec.Port = &port
	replicas := int32(3)
	app.Spec.Replicas = &replicas
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-stream.ResultChan():
		observed, ok := event.Object.(*api.Application)
		if event.Type != watch.Modified || !ok || observed.UID != app.UID || observed.Generation != 2 || observed.Spec.Port == nil || *observed.Spec.Port != port ||
			observed.Spec.Replicas == nil || *observed.Spec.Replicas != replicas {
			t.Fatal("unexpected Application watch event")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(app.UID)))
	control := &api.ApplicationControl{
		ObjectMeta: metav1.ObjectMeta{Namespace: systemNamespace, Name: "app-" + digest[:32] + "." + digest[32:]},
		Spec:       api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: app.Namespace, Name: app.Name, UID: app.UID}, Intent: api.IntentStopped},
	}
	if err := c.Create(ctx, control); err != nil {
		t.Fatal(err)
	}
	if control.Generation != 1 || control.UID == "" {
		t.Fatal("missing control identity")
	}
	var controls api.ApplicationControlList
	if err := c.List(ctx, &controls, client.InNamespace(systemNamespace)); err != nil {
		t.Fatal(err)
	}
	if len(controls.Items) != 1 || controls.Items[0].Spec != control.Spec {
		t.Fatal("control did not round trip")
	}
	for name, change := range map[string]func(*api.ApplicationControlSpec){
		"uid":            func(s *api.ApplicationControlSpec) { s.ApplicationRef.UID = other.UID },
		"name":           func(s *api.ApplicationControlSpec) { s.ApplicationRef.Name = "other" },
		"namespace":      func(s *api.ApplicationControlSpec) { s.ApplicationRef.Namespace = other.Namespace },
		"missing-intent": func(s *api.ApplicationControlSpec) { s.Intent = "" },
		"missing-uid":    func(s *api.ApplicationControlSpec) { s.ApplicationRef.UID = "" },
	} {
		bad := control.DeepCopy()
		change(&bad.Spec)
		if err := c.Update(ctx, bad); !apierrors.IsInvalid(err) {
			t.Fatalf("%s: expected schema rejection, got %v", name, err)
		}
	}
	var stored api.ApplicationControl
	if err := c.Get(ctx, client.ObjectKeyFromObject(control), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Spec != control.Spec || stored.Generation != 1 {
		t.Fatal("rejected update changed control")
	}
	checkAccess(t, ctx, env, kube, c, control, &app)
	control.Spec.Intent = api.IntentRunning
	if err := c.Update(ctx, control); err != nil {
		t.Fatal(err)
	}
	if control.Generation != 2 {
		t.Fatal("control generation did not advance")
	}
	spec := app.Spec
	app.Status = api.ApplicationStatus{
		ObservedGeneration: app.Generation,
		ObservedControl:    &api.ControlObservation{UID: control.UID, Generation: control.Generation},
		Conditions:         []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, ObservedGeneration: app.Generation, Reason: "Starting", Message: "Waiting for the target", LastTransitionTime: metav1.Now()}},
	}
	app.Spec.Image = "ignored-status-write"
	if err := c.Status().Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	var current api.Application
	if err := c.Get(ctx, client.ObjectKeyFromObject(&app), &current); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(current.Spec, spec) || current.Generation != 2 {
		t.Fatal("status update changed spec or generation")
	}
	if !reflect.DeepEqual(current.Status, app.Status) || current.Status.ObservedGeneration != 2 || current.Status.ObservedControl == nil || len(current.Status.Conditions) != 1 {
		t.Fatal("status did not round trip")
	}
	for field, patch := range map[string]string{
		"unknown root":      `{"unavailable":true}`,
		"unknown resources": `{"spec":{"resources":{"limits":{"extra":1}}}}`,
		"envFrom":           `{"spec":{"envFrom":[]}}`,
		"raw probe":         `{"spec":{"probe":{"readiness":{"path":"/","exec":{}}}}}`,
		"domain":            `{"spec":{"domain":"example.test"}}`,
		"lifecycle":         `{"spec":{"state":"running"}}`,
	} {
		err := c.Patch(ctx, current.DeepCopy(), client.RawPatch("application/merge-patch+json", []byte(patch)))
		if err == nil || !strings.Contains(err.Error(), "unknown field at admission") {
			t.Fatalf("%s: raw field did not reach admission: %v", field, err)
		}
	}
	// An update to the binding is already rejected by CEL. Exercise unknown
	// nested fields on create, before the immutability rule applies.
	rawControl := &unstructured.Unstructured{}
	rawControl.SetGroupVersionKind(api.GroupVersion.WithKind("ApplicationControl"))
	rawControl.SetNamespace(systemNamespace)
	rawControl.SetName("invalid-control")
	ref := map[string]any{"namespace": app.Namespace, "name": app.Name, "uid": string(app.UID), "extra": true}
	rawControl.Object["spec"] = map[string]any{"intent": "stopped", "applicationRef": ref}
	if err := c.Create(ctx, rawControl); !apierrors.IsForbidden(err) || !strings.Contains(err.Error(), "unknown field at admission") {
		t.Fatalf("nested control field did not reach admission: %v", err)
	}
	delete(ref, "extra")
	for _, key := range []string{"name", "namespace", "uid"} {
		value := ref[key]
		delete(ref, key)
		if err := c.Create(ctx, rawControl); !apierrors.IsInvalid(err) {
			t.Fatalf("missing %s: %v", key, err)
		}
		ref[key] = value
	}
	// Ordinary JSON preserves explicit null, unlike a merge patch.
	raw := &unstructured.Unstructured{}
	raw.SetGroupVersionKind(api.GroupVersion.WithKind("Application"))
	if err := c.Get(ctx, client.ObjectKeyFromObject(&current), raw); err != nil {
		t.Fatal(err)
	}
	if err := unstructured.SetNestedField(raw.Object, nil, "spec", "port"); err != nil {
		t.Fatal(err)
	}
	if err := c.Update(ctx, raw); !apierrors.IsForbidden(err) || !strings.Contains(err.Error(), "explicit null port at admission") {
		t.Fatalf("port null lost on update: %v", err)
	}
	raw.SetName("null-port")
	raw.SetResourceVersion("")
	raw.SetUID("")
	if err := c.Create(ctx, raw); !apierrors.IsForbidden(err) || !strings.Contains(err.Error(), "explicit null port at admission") {
		t.Fatalf("port null lost on create: %v", err)
	}
	bad := current.DeepCopy()
	bad.Spec.Resources.Requests.CPU = ""
	if err := c.Update(ctx, bad); !apierrors.IsInvalid(err) {
		t.Fatalf("empty quantity accepted: %v", err)
	}
	var again api.Application
	if err := c.Get(ctx, client.ObjectKeyFromObject(&current), &again); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Spec, spec) || again.Generation != current.Generation {
		t.Fatal("rejected update changed the Application")
	}
	for _, obj := range []client.Object{control, &again, other} {
		if err := c.Delete(ctx, obj); err != nil {
			t.Fatal(err)
		}
		if err := c.Get(ctx, client.ObjectKeyFromObject(obj), obj); !apierrors.IsNotFound(err) {
			t.Fatalf("expected deletion: %v", err)
		}
	}
}

func checkAccess(t *testing.T, ctx context.Context, env *envtest.Environment, kube *kubernetes.Clientset, admin client.Client, control *api.ApplicationControl, app *api.Application) {
	t.Helper()
	actor, err := env.AddUser(envtest.User{Name: "fixture-author"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	author, err := client.New(actor.Config(), client.Options{Scheme: admin.Scheme()})
	if err != nil {
		t.Fatal(err)
	}
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "author", Namespace: app.Namespace}, Rules: []rbacv1.PolicyRule{{
		APIGroups: []string{api.GroupVersion.Group}, Resources: []string{"applications"}, Verbs: []string{"get", "update"},
	}}}
	if _, err := kube.RbacV1().Roles(app.Namespace).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	binding := &rbacv1.RoleBinding{ObjectMeta: role.ObjectMeta, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbacv1.Subject{{Kind: "User", APIGroup: rbacv1.GroupName, Name: "fixture-author"}}}
	if _, err := kube.RbacV1().RoleBindings(app.Namespace).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	// Wait for the authorization cache to observe the new binding.
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
		err := author.Get(ctx, client.ObjectKeyFromObject(app), &api.Application{})
		if apierrors.IsForbidden(err) {
			return false, nil
		}
		return err == nil, err
	}); err != nil {
		t.Fatal(err)
	}
	if err := author.Update(ctx, app.DeepCopy()); err != nil {
		t.Fatalf("author update: %v", err)
	}
	if err := author.Update(ctx, control.DeepCopy()); !apierrors.IsForbidden(err) {
		t.Fatalf("expected control write denied, got %v", err)
	}
	if err := author.Status().Update(ctx, app.DeepCopy()); !apierrors.IsForbidden(err) {
		t.Fatalf("expected status write denied, got %v", err)
	}
	t.Log("fixture-author could update Application but could not update status or control")
}
