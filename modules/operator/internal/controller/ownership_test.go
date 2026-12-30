package controller

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestResourceName(t *testing.T) {
	for _, name := range []string{"a", "a.b", strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63)} {
		got, err := ResourceName(name, "deployment")
		if err != nil || len(validation.IsDNS1123Label(got)) != 0 || len(got) > 63 {
			t.Fatalf("%q: %q %v", name, got, err)
		}
		again, _ := ResourceName(name, "deployment")
		if got != again {
			t.Fatal("unstable name")
		}
	}
	a, _ := ResourceName("a.b", "service")
	b, _ := ResourceName("a-b", "service")
	d, _ := ResourceName("a.b", "ingress")
	if a == b || a == d {
		t.Fatal("collision")
	}
	long := strings.Repeat("x", 62)
	x, err := ResourceName(long+"a", "deployment")
	if err != nil {
		t.Fatal(err)
	}
	y, err := ResourceName(long+"b", "deployment")
	if err != nil || x == y {
		t.Fatal("truncated name collision")
	}
	if _, err := ResourceName("valid", "invalid.role"); err == nil {
		t.Fatal("invalid role accepted")
	}
}
func TestSelector(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "ns", UID: "123"}}
	before := SelectorLabels(app)
	// The baseline API exposes only image, port and four resource quantities.
	// Neither helper inspects workload settings, including future replica/env fields.
	port := int32(8080)
	changes := map[string]func(*api.ApplicationSpec){
		"image":           func(s *api.ApplicationSpec) { s.Image = "nginx:changed" },
		"port":            func(s *api.ApplicationSpec) { s.Port = &port },
		"requests.cpu":    func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "200m" },
		"requests.memory": func(s *api.ApplicationSpec) { s.Resources.Requests.Memory = "128Mi" },
		"limits.cpu":      func(s *api.ApplicationSpec) { s.Resources.Limits.CPU = "500m" },
		"limits.memory":   func(s *api.ApplicationSpec) { s.Resources.Limits.Memory = "256Mi" },
	}
	for field, change := range changes {
		t.Run(field, func(t *testing.T) {
			changed := app.DeepCopy()
			change(&changed.Spec)
			changed.Generation++
			if !reflect.DeepEqual(before, SelectorLabels(changed)) {
				t.Fatal("selector changed")
			}
			for _, role := range []string{"deployment", "service", "ingress"} {
				original, err := ResourceName(app.Name, role)
				if err != nil {
					t.Fatal(err)
				}
				updated, err := ResourceName(changed.Name, role)
				if err != nil || updated != original {
					t.Fatalf("%s name changed: %v", role, err)
				}
			}
		})
	}
	app.UID = "456"
	if reflect.DeepEqual(before, SelectorLabels(app)) {
		t.Fatal("UID not represented")
	}
}
func TestOwnership(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "ns", UID: "current"}}
	yes, no := true, false
	ref := metav1.OwnerReference{APIVersion: api.GroupVersion.String(), Kind: "Application", Name: "a", UID: app.UID, Controller: &yes}
	old := ref
	old.UID = "old"
	foreign := ref
	foreign.Name = "foreign"
	noncontroller := ref
	noncontroller.Controller = &no
	tests := []struct {
		name, ns string
		refs     []metav1.OwnerReference
		valid    bool
	}{
		{"valid", "ns", []metav1.OwnerReference{ref}, true}, {"unowned", "ns", nil, false}, {"namespace", "other", []metav1.OwnerReference{ref}, false}, {"old", "ns", []metav1.OwnerReference{old}, false}, {"foreign", "ns", []metav1.OwnerReference{foreign}, false}, {"noncontroller", "ns", []metav1.OwnerReference{noncontroller}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "child", Namespace: tt.ns, OwnerReferences: tt.refs}}
			before := obj.DeepCopy()
			err := VerifyOwned(obj, app)
			if (err == nil) != tt.valid {
				t.Fatalf("unexpected result %v", err)
			}
			var c *OwnershipConflict
			if err != nil && !errors.As(err, &c) {
				t.Fatalf("wrong error: %v", err)
			}
			if !reflect.DeepEqual(before, obj) {
				t.Fatal("mutated input")
			}
		})
	}
}
func TestOwnershipForeignUnchanged(t *testing.T) {
	s := runtime.NewScheme()
	_ = api.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "ns", UID: "current"}}
	foreign := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "child", Namespace: "ns", Annotations: map[string]string{"other": "keep"}}, Data: map[string]string{"sensitive": "keep"}}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(foreign).Build()
	var before corev1.ConfigMap
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(foreign), &before); err != nil {
		t.Fatal(err)
	}
	err := EnsureOwnedChild(t.Context(), c, c, s, app, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "child", Namespace: "ns"}}, func(o client.Object) error {
		o.(*corev1.ConfigMap).Data = map[string]string{"changed": "yes"}
		return nil
	})
	var collision *OwnershipConflict
	if !errors.As(err, &collision) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("unexpected error: %v", err)
	}
	var after corev1.ConfigMap
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(foreign), &after); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("foreign changed: %v", err)
	}
	var list corev1.ConfigMapList
	if err := c.List(t.Context(), &list); err != nil || len(list.Items) != 1 {
		t.Fatal("alternate child")
	}
}

func TestOwnershipCreatedReferenceDoesNotBlockDeletion(t *testing.T) {
	s := runtime.NewScheme()
	_ = api.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "ns", UID: "current"}}
	c := fake.NewClientBuilder().WithScheme(s).Build()
	child := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "child", Namespace: "ns"}}
	if err := EnsureOwnedChild(t.Context(), c, c, s, app, child, func(client.Object) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(child), child); err != nil {
		t.Fatal(err)
	}
	ref := metav1.GetControllerOf(child)
	if ref == nil || ref.BlockOwnerDeletion == nil || *ref.BlockOwnerDeletion {
		t.Fatal("expected non-blocking controller owner reference")
	}
}

func TestOwnershipControlBinding(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "project", UID: "current"}}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}, Intent: api.IntentStopped}}
	if err := VerifyControl(control, app); err != nil {
		t.Fatal(err)
	}
	tests := map[string]func(*api.ApplicationControl){
		"name": func(c *api.ApplicationControl) { c.Name = "other" }, "namespace": func(c *api.ApplicationControl) { c.Namespace = "project" },
		"uid": func(c *api.ApplicationControl) { c.Spec.ApplicationRef.UID = "old" }, "application name": func(c *api.ApplicationControl) { c.Spec.ApplicationRef.Name = "other" },
		"application namespace": func(c *api.ApplicationControl) { c.Spec.ApplicationRef.Namespace = "other" }, "owner reference": func(c *api.ApplicationControl) { c.OwnerReferences = []metav1.OwnerReference{{Name: "app"}} },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			candidate := control.DeepCopy()
			change(candidate)
			if err := VerifyControl(candidate, app); err == nil {
				t.Fatal("accepted invalid binding")
			}
		})
	}
}

func TestOwnershipOrphanReadFailureAndAmbiguity(t *testing.T) {
	s := runtime.NewScheme()
	_ = api.AddToScheme(s)
	ref := api.ApplicationReference{Name: "gone", Namespace: "project", UID: "old"}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(ref.UID), Namespace: api.SystemNamespace, UID: "control", ResourceVersion: "1"}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(control).Build()
	reader := failingReader{Reader: c, key: client.ObjectKey{Namespace: ref.Namespace, Name: ref.Name}}
	if err := CleanupOrphanControl(t.Context(), c, reader, control.Name); err == nil {
		t.Fatal("failed read treated as absence")
	}
	var stored api.ApplicationControl
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(control), &stored); err != nil {
		t.Fatal("control removed after failed read")
	}
	stored.Finalizers = []string{"example.test/ambiguous"}
	if err := c.Update(t.Context(), &stored); err != nil {
		t.Fatal(err)
	}
	var collision *OwnershipConflict
	if err := CleanupOrphanControl(t.Context(), c, c, control.Name); !errors.As(err, &collision) {
		t.Fatalf("ambiguous control not quarantined: %v", err)
	}
}
