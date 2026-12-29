package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	admissionv1 "k8s.io/api/admission/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

type failedReader struct {
	client.Reader
	err error
}

func (r failedReader) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return r.err
}

func TestControlReadFailure(t *testing.T) {
	ref := api.ApplicationReference{Namespace: "demo", Name: "web", UID: "instance"}
	control := api.ApplicationControl{
		ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(ref.UID), Namespace: api.SystemNamespace},
		Spec:       api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped},
	}
	raw, err := json.Marshal(control)
	if err != nil {
		t.Fatal(err)
	}
	req := admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{Operation: admissionv1.Create, Resource: metav1.GroupVersionResource{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Resource: "applicationcontrols"}}}
	req.UserInfo.Groups = []string{Provisioners}
	req.Object.Raw = raw
	for _, tc := range []struct {
		name string
		err  error
		code int32
	}{
		{"temporary", errors.New("sensitive diagnostic"), http.StatusServiceUnavailable},
		{"missing", apierrors.NewNotFound(schema.GroupResource{Group: api.GroupVersion.Group, Resource: "applications"}, ref.Name), http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := Handler{Reader: failedReader{err: tc.err}}.Handle(t.Context(), req)
			if resp.Allowed || resp.Result == nil || resp.Result.Code != tc.code || strings.Contains(resp.Result.Message, "sensitive diagnostic") {
				t.Fatalf("unexpected response: %v", resp.Result)
			}
		})
	}
}
