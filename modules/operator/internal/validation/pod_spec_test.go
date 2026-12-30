package validation_test

import (
	"fmt"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admission/v1"
	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func TestRejectPodSpecEscape(t *testing.T) {
	handler := webhook.Handler{}
	for _, field := range []string{
		`"securityContext":{"privileged":true}`,
		`"serviceAccountName":"privileged"`,
		`"volumes":[{"name":"host","hostPath":{"path":"/"}}]`,
		`"hostNetwork":true`, `"hostPID":true`, `"hostIPC":true`,
		`"containers":[{"name":"extra","image":"nginx"}]`,
		`"ports":[{"hostPort":80}]`,
	} {
		raw := fmt.Sprintf(`{"metadata":{"namespace":"project","name":"web"},"spec":{"image":"nginx","resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}},%s}}`, field)
		req := admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{Operation: admissionv1.Create, Resource: metav1.GroupVersionResource{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Resource: "applications"}, Kind: metav1.GroupVersionKind{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Kind: "Application"}, UserInfo: authv1.UserInfo{Groups: []string{webhook.Provisioners}}, Object: runtime.RawExtension{Raw: []byte(raw)}}}
		response := handler.Handle(t.Context(), req)
		if response.Allowed || response.Result == nil || response.Result.Reason != metav1.StatusReasonInvalid || response.Result.Details == nil || len(response.Result.Details.Causes) != 1 || response.Result.Details.Causes[0].Field != "spec" {
			t.Fatalf("unsupported input did not fail strict admission: %s", field)
		}
	}
}
