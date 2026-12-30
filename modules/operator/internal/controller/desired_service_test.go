package controller

import (
	"errors"
	"reflect"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestDesiredService(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "one"}}
	if got, err := desiredService(app); err != nil || got != nil {
		t.Fatalf("worker: %v %v", got, err)
	}
	port := int32(8080)
	app.Spec.Port = &port
	s, err := desiredService(app)
	if err != nil {
		t.Fatal(err)
	}
	if s.Spec.Type != corev1.ServiceTypeClusterIP || !reflect.DeepEqual(s.Spec.Selector, SelectorLabels(app)) || len(s.Spec.Ports) != 1 || s.Spec.Ports[0] != (corev1.ServicePort{Name: "app", Protocol: corev1.ProtocolTCP, Port: 8080, TargetPort: intstr.FromString("app")}) {
		t.Fatal("unexpected Service")
	}
}

func TestServiceOwnership(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "current"}}
	yes := true
	for _, owner := range []metav1.OwnerReference{
		{APIVersion: api.GroupVersion.String(), Kind: "Application", Name: "web", UID: "old", Controller: &yes},
		{APIVersion: api.GroupVersion.String(), Kind: "Application", Name: "foreign", UID: "current", Controller: &yes},
	} {
		service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "child", Namespace: "project", OwnerReferences: []metav1.OwnerReference{owner}}}
		var conflict *OwnershipConflict
		if err := VerifyOwned(service, app); !errors.As(err, &conflict) || conflict.Kind != "Service" {
			t.Fatalf("expected bounded Service conflict: %v", err)
		}
	}
}

func TestServiceFailureRedactsAPIResponse(t *testing.T) {
	cause := errors.New("untrusted response containing private values")
	err := serviceFailure("PatchFailed", cause)
	if err.Error() != "Service: PatchFailed" || !errors.Is(err, cause) {
		t.Fatal("expected a bounded reason and preserved cause")
	}
}

func TestServicePatchPreservesAllocation(t *testing.T) {
	port := int32(9090)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "one"}, Spec: api.ApplicationSpec{Port: &port}}
	want, err := desiredService(app)
	if err != nil {
		t.Fatal(err)
	}
	family := corev1.IPv4Protocol
	policy := corev1.IPFamilyPolicySingleStack
	current := want.DeepCopy()
	current.Annotations = map[string]string{"user": "kept"}
	current.Spec.ClusterIP = "10.0.0.1"
	current.Spec.ClusterIPs = []string{"10.0.0.1"}
	current.Spec.IPFamilies = []corev1.IPFamily{family}
	current.Spec.IPFamilyPolicy = &policy
	appProtocol := "http"
	current.Spec.Ports[0].AppProtocol = &appProtocol
	before := current.DeepCopy()
	current.Spec.Ports[0].Port = 8080
	projectService(current, want)
	if !reflect.DeepEqual(current, before) {
		t.Fatal("managed projection lost defaults or metadata")
	}
}
