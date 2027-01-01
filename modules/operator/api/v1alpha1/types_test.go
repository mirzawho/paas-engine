package v1alpha1

import (
	"encoding/json"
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
	if s.Recognizes(GroupVersion.WithKind("ApplicationControl")) {
		t.Fatal("obsolete API is registered")
	}
	decoder := serializer.NewCodecFactory(s).UniversalDeserializer()
	for kind, want := range map[string]runtime.Object{
		"Application": &Application{}, "ApplicationList": &ApplicationList{},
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
		Status:     ApplicationStatus{Replicas: new(int32), Conditions: []metav1.Condition{{Type: "Ready"}}},
	}}}
	other := apps.DeepCopy()
	clone := &other.Items[0]
	clone.Labels["app"] = "changed"
	*clone.Spec.Port = 8080
	*clone.Spec.Replicas = 1
	*clone.Status.Replicas = 2
	clone.Status.Conditions[0].Type = "Stopped"
	original := &apps.Items[0]
	if original.Labels["app"] != "web" || *original.Spec.Port != 80 || *original.Spec.Replicas != 3 || *original.Status.Replicas != 0 || original.Status.Conditions[0].Type != "Ready" {
		t.Fatal("mutating the copy changed the application")
	}
}

func TestReplicaJSON(t *testing.T) {
	for _, input := range []string{`{}`, `{"replicas":0}`, `{"replicas":1}`} {
		var s ApplicationSpec
		if err := json.Unmarshal([]byte(input), &s); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if input == "{}" && s.Replicas != nil || input != "{}" && (s.Replicas == nil || result["replicas"] != float64(*s.Replicas)) {
			t.Fatalf("lost count in %s", input)
		}
	}
}
