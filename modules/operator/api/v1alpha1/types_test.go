package v1alpha1

import (
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
)

func TestScheme(t *testing.T) {
	s := runtime.NewScheme()
	for range 2 {
		if err := AddToScheme(s); err != nil {
			t.Fatal(err)
		}
	}
	decoder := serializer.NewCodecFactory(s).UniversalDeserializer()
	for kind, want := range map[string]runtime.Object{
		"Application": &Application{}, "ApplicationList": &ApplicationList{},
		"ApplicationControl": &ApplicationControl{}, "ApplicationControlList": &ApplicationControlList{},
	} {
		obj, gvk, err := decoder.Decode([]byte(`{"apiVersion":"paas.mhmirzaei.ir/v1alpha1","kind":"`+kind+`"}`), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if *gvk != GroupVersion.WithKind(kind) || !s.Recognizes(*gvk) || obj.GetObjectKind().GroupVersionKind() != *gvk || reflect.TypeOf(obj) != reflect.TypeOf(want) {
			t.Fatalf("unexpected type for %s: %T %s", kind, obj, gvk)
		}
		if kinds, _, err := s.ObjectKinds(obj); err != nil || len(kinds) != 1 {
			t.Fatalf("registration of %s: %v %v", kind, kinds, err)
		}
	}
}

func TestDeepCopy(t *testing.T) {
	port := int32(80)
	replicas := int32(3)
	apps := &ApplicationList{Items: []Application{{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
		Spec:       ApplicationSpec{Port: &port, Replicas: &replicas},
		Status:     ApplicationStatus{ObservedControl: &ControlObservation{UID: "uid", Generation: 1}, Conditions: []metav1.Condition{{Type: "Ready"}}},
	}}}
	other := apps.DeepCopy()
	clone := &other.Items[0]
	clone.Labels["app"] = "changed"
	*clone.Spec.Port = 8080
	*clone.Spec.Replicas = 1
	clone.Status.ObservedControl.Generation = 2
	clone.Status.Conditions[0].Type = "Stopped"
	original := &apps.Items[0]
	if original.Labels["app"] != "web" || *original.Spec.Port != 80 || *original.Spec.Replicas != 3 || original.Status.ObservedControl.Generation != 1 || original.Status.Conditions[0].Type != "Ready" {
		t.Fatal("mutating the copy changed the application")
	}
	controls := &ApplicationControlList{Items: []ApplicationControl{{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"key": "value"}}, Spec: ApplicationControlSpec{Intent: IntentStopped}}}}
	copied := controls.DeepCopy()
	copied.Items[0].Annotations["key"] = "other"
	copied.Items[0].Spec.Intent = IntentRunning
	if controls.Items[0].Annotations["key"] != "value" || controls.Items[0].Spec.Intent != IntentStopped {
		t.Fatal("mutating the copy changed the control")
	}
}
