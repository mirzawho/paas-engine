package controller

import (
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

// TestRequireTheApplicationControllerOwnerAndUID checks the shared ownership
// decision only. Reconcile operations and create-race rereads require their own
// integration tests when those paths are implemented.
func TestRequireTheApplicationControllerOwnerAndUID(t *testing.T) {
	controller := true
	notController := false
	valid := metav1.OwnerReference{
		APIVersion: "paas.mhmirzaei.ir/v1alpha1", Kind: "Application",
		Name: "example", UID: types.UID("application-current"), Controller: &controller,
	}
	changed := func(change func(*metav1.OwnerReference)) []metav1.OwnerReference {
		ref := valid
		change(&ref)
		return []metav1.OwnerReference{ref}
	}
	cases := []struct {
		name           string
		owners         []metav1.OwnerReference
		namespace      string
		applicationUID types.UID
		allowed        bool
	}{
		{"same controller", []metav1.OwnerReference{valid}, "example-space", "application-current", true},
		{"same group other version", changed(func(r *metav1.OwnerReference) { r.APIVersion = "paas.mhmirzaei.ir/v2" }), "example-space", "application-current", true},
		{"ownerless", nil, "example-space", "application-current", false},
		{"noncontroller", changed(func(r *metav1.OwnerReference) { r.Controller = &notController }), "example-space", "application-current", false},
		{"controller flag missing", changed(func(r *metav1.OwnerReference) { r.Controller = nil }), "example-space", "application-current", false},
		{"foreign application", changed(func(r *metav1.OwnerReference) { r.Name = "another"; r.UID = "another-uid" }), "example-space", "application-current", false},
		{"old application UID", changed(func(r *metav1.OwnerReference) { r.UID = "application-old" }), "example-space", "application-current", false},
		{"empty owner UID", changed(func(r *metav1.OwnerReference) { r.UID = "" }), "example-space", "application-current", false},
		{"wrong owner name", changed(func(r *metav1.OwnerReference) { r.Name = "another" }), "example-space", "application-current", false},
		{"wrong kind", changed(func(r *metav1.OwnerReference) { r.Kind = "Deployment" }), "example-space", "application-current", false},
		{"wrong group", changed(func(r *metav1.OwnerReference) { r.APIVersion = "other.example.test/v1alpha1" }), "example-space", "application-current", false},
		{"malformed API version", changed(func(r *metav1.OwnerReference) { r.APIVersion = "paas.mhmirzaei.ir/v1/extra" }), "example-space", "application-current", false},
		{"core API version", changed(func(r *metav1.OwnerReference) { r.APIVersion = "v1" }), "example-space", "application-current", false},
		{"cross namespace", []metav1.OwnerReference{valid}, "another-space", "application-current", false},
		{"empty application UID", []metav1.OwnerReference{valid}, "example-space", "", false},
		{"unrelated noncontroller owner retained", append(changed(func(r *metav1.OwnerReference) {
			r.Name = "observer"
			r.UID = "observer-uid"
			r.Controller = &notController
		}), valid), "example-space", "application-current", true},
	}
	resources := []struct {
		name string
		make func(metav1.ObjectMeta) metav1.Object
	}{
		{"Deployment", func(meta metav1.ObjectMeta) metav1.Object { return &appsv1.Deployment{ObjectMeta: meta} }},
		{"Service", func(meta metav1.ObjectMeta) metav1.Object {
			return &corev1.Service{ObjectMeta: meta, Spec: corev1.ServiceSpec{ClusterIP: "10.0.0.10"}}
		}},
		{"Ingress", func(meta metav1.ObjectMeta) metav1.Object { return &networkingv1.Ingress{ObjectMeta: meta} }},
	}
	for _, kind := range resources {
		t.Run(kind.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					application := &metav1.PartialObjectMetadata{
						TypeMeta:   metav1.TypeMeta{APIVersion: "paas.mhmirzaei.ir/v1alpha1", Kind: "Application"},
						ObjectMeta: metav1.ObjectMeta{Name: "example", Namespace: "example-space", UID: tc.applicationUID},
					}
					resource := kind.make(metav1.ObjectMeta{
						Name: "example", Namespace: tc.namespace, UID: "resource-uid",
						OwnerReferences: tc.owners, Labels: map[string]string{"app": "example"},
						Annotations: map[string]string{"unrelated.example.test/note": "preserve"},
					})
					before := resource.(runtime.Object).DeepCopyObject()
					beforeApplication := application.DeepCopy()
					err := checkOwnership(resource, application)
					if (err == nil) != tc.allowed {
						t.Errorf("checkOwnership() error=%v; allowed=%v", err, tc.allowed)
					}
					if !reflect.DeepEqual(resource, before) {
						t.Error("ownership check changed the resource")
					}
					if !reflect.DeepEqual(application, beforeApplication) {
						t.Error("ownership check changed the Application")
					}
				})
			}
		})
	}
}
