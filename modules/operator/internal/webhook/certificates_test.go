package webhook

import (
	"os"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestServiceWiring(t *testing.T) {
	data, err := os.ReadFile("../../config/webhook/service.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var service corev1.Service
	if err := yaml.UnmarshalStrict(data, &service); err != nil {
		t.Fatal(err)
	}
	if service.Namespace != api.SystemNamespace || service.Name != ServiceName || len(service.Spec.Ports) != 1 || service.Spec.Ports[0].TargetPort.IntVal != Port || service.Spec.Ports[0].Port != 443 || len(service.Spec.Selector) == 0 {
		t.Fatal("webhook Service does not match the admission endpoint")
	}
}

func TestRegistrationNeedsTrust(t *testing.T) {
	if _, err := Registration(nil); err == nil {
		t.Fatal("missing CA accepted")
	}
	if _, err := Registration([]byte("invalid")); err == nil {
		t.Fatal("non-certificate input accepted")
	}
	if _, _, err := NewServer("", Port, t.TempDir(), nil, nil); err == nil {
		t.Fatal("missing API reader accepted")
	}
}
