package webhook

import (
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func TestNativeAdmission(t *testing.T) {
	req := admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{
		Operation: admissionv1.Update, Namespace: "demo", Name: "web",
		Resource: metav1.GroupVersionResource{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Resource: "applications"},
		Kind:     metav1.GroupVersionKind{Group: "autoscaling", Version: "v1", Kind: "Scale"}, SubResource: "scale",
	}}
	const scale = `{"apiVersion":"autoscaling/v1","kind":"Scale","metadata":{"name":"web","namespace":"demo","uid":"instance"},"spec":`
	req.OldObject.Raw = []byte(scale + `{"replicas":1}}`)
	for _, tc := range []struct {
		spec    string
		invalid string
	}{
		{`{}`, ""}, {`{"replicas":0}`, ""}, {`{"replicas":3}`, ""},
		{`{"replicas":-1}`, "spec.replicas"}, {`{"replicas":"3"}`, "spec.replicas"},
		{`{"replicas":1.5}`, "spec.replicas"}, {`{"replicas":true}`, "spec.replicas"},
		{`{"replicas":null}`, "spec.replicas"}, {`{"replicas":2147483648}`, "spec.replicas"},
		{`{"replicas":3,"image":"hidden"}`, "spec"},
	} {
		req.Object.Raw = []byte(scale + tc.spec + `}`)
		answer := (Handler{}).Handle(t.Context(), req)
		if answer.Allowed != (tc.invalid == "") {
			t.Errorf("scale %s: allowed=%t", tc.spec, answer.Allowed)
		}
		if tc.invalid != "" && (answer.Result == nil || answer.Result.Reason != metav1.StatusReasonInvalid ||
			answer.Result.Details == nil || len(answer.Result.Details.Causes) != 1 ||
			answer.Result.Details.Causes[0].Field != tc.invalid) {
			t.Errorf("scale %s: expected invalid field %s", tc.spec, tc.invalid)
		}
	}
	req.Object.Raw = []byte(scale + `{"replicas":3}}`)
	for _, bad := range []func(*admission.Request){
		func(r *admission.Request) { r.Operation = admissionv1.Create }, func(r *admission.Request) { r.Kind.Kind = "Application" }, func(r *admission.Request) { r.Name = "other" }, func(r *admission.Request) { r.Namespace = "other" }, func(r *admission.Request) { r.SubResource = "status" }, func(r *admission.Request) { r.Resource.Resource = "applicationcontrols" },
	} {
		copy := req
		bad(&copy)
		if (Handler{}).Handle(t.Context(), copy).Allowed {
			t.Errorf("invalid scale envelope accepted")
		}
	}
	req.SubResource = ""
	req.Kind = metav1.GroupVersionKind{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Kind: "Application"}
	const app = `{"apiVersion":"paas.mhmirzaei.ir/v1alpha1","kind":"Application","metadata":{"name":"web","namespace":"demo","uid":"instance","annotations":{"kubectl.kubernetes.io/last-applied-configuration":"example"}},"spec":{"image":"nginx","resources":{"requests":{"cpu":"100m","memory":"64Mi"},"limits":{"cpu":"250m","memory":"128Mi"}}}}`
	req.OldObject.Raw = []byte(app)
	req.Object.Raw = []byte(app)
	if !(Handler{}).Handle(t.Context(), req).Allowed {
		t.Fatal("ordinary update rejected")
	}
}
