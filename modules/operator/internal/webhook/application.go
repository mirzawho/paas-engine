// Package webhook enforces the raw admission boundary for the baseline APIs.
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"unicode/utf8"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/validation"
	admissionv1 "k8s.io/api/admission/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
	kjson "sigs.k8s.io/json"
)

const (
	Provisioners = "paas-engine:provisioners"
	Writers      = "paas-engine:configuration-writers"
	Managers     = "paas-engine:management"
)

// Handler must use an authoritative API reader. RBAC grants access to the
// specific namespace or control name; admission constrains the write itself.
type Handler struct {
	Reader client.Reader
}

func (h Handler) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.SubResource != "" || req.Resource.Group != api.GroupVersion.Group || req.Resource.Version != api.GroupVersion.Version ||
		(req.Operation != admissionv1.Create && req.Operation != admissionv1.Update) {
		return admission.Denied("unsupported admission request")
	}
	group := Provisioners
	switch req.Resource.Resource {
	case "applications":
		if req.Operation == admissionv1.Update {
			group = Writers
		}
	case "applicationcontrols":
		if req.Operation == admissionv1.Update {
			group = Managers
		}
	default:
		return admission.Denied("unsupported resource")
	}
	if !slices.Contains(req.UserInfo.Groups, group) {
		return admission.Denied("writer role required")
	}
	if req.Resource.Resource == "applications" {
		return validateApplication(req)
	}
	return h.validateControl(ctx, req)
}

func invalid(req admission.Request, errs field.ErrorList) admission.Response {
	status := apierrors.NewInvalid(api.GroupVersion.WithKind(req.Kind.Kind).GroupKind(), req.Name, errs)
	return admission.Response{AdmissionResponse: admissionv1.AdmissionResponse{Result: &status.ErrStatus}}
}

func decodeStrict(raw []byte, target any) bool {
	if !utf8.Valid(raw) {
		return false
	}
	problems, err := kjson.UnmarshalStrict(raw, target)
	return err == nil && len(problems) == 0
}

// The server owns these three fields. All other metadata must be unchanged,
// including labels, annotations, finalizers and owner references.
func sameMetadata(before, after metav1.ObjectMeta) bool {
	before.ResourceVersion = after.ResourceVersion
	before.Generation = after.Generation
	before.ManagedFields = after.ManagedFields
	return reflect.DeepEqual(before, after)
}

func validateApplication(req admission.Request) admission.Response {
	var app api.Application
	if !decodeStrict(req.Object.Raw, &app) {
		return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec"), nil, "unknown or invalid field")})
	}
	var raw struct {
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(req.Object.Raw, &raw); err != nil {
		return admission.Denied("invalid application")
	}
	for _, name := range []string{"port", "replicas"} {
		if string(raw.Spec[name]) == "null" {
			return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", name), nil, "explicit null is not permitted")})
		}
	}
	if p, ok := raw.Spec["probe"]; ok {
		if string(p) == "null" {
			return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", "probe"), nil, "explicit null is not permitted")})
		}
		var probes map[string]json.RawMessage
		if json.Unmarshal(p, &probes) != nil {
			return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", "probe"), nil, "invalid probe")})
		}
		for _, name := range []string{"startup", "readiness"} {
			if value, exists := probes[name]; exists {
				if string(value) == "null" {
					return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", "probe", name), nil, "explicit null is not permitted")})
				}
				var object map[string]json.RawMessage
				if json.Unmarshal(value, &object) != nil || string(object["path"]) == "null" {
					return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", "probe", name, "path"), nil, "invalid path")})
				}
			}
		}
	}
	if req.Operation == admissionv1.Update {
		var before api.Application
		if !decodeStrict(req.OldObject.Raw, &before) || !sameMetadata(before.ObjectMeta, app.ObjectMeta) {
			return admission.Denied("application metadata is protected")
		}
	}
	if errs := validation.Application(app.Spec); len(errs) > 0 {
		return invalid(req, errs)
	}
	return admission.Allowed("")
}

func (h Handler) validateControl(ctx context.Context, req admission.Request) admission.Response {
	var control api.ApplicationControl
	if !decodeStrict(req.Object.Raw, &control) {
		return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec"), nil, "unknown or invalid field")})
	}
	if len(control.Finalizers) != 0 || len(control.Labels) != 0 || len(control.Annotations) != 0 || len(control.OwnerReferences) != 0 {
		return admission.Denied("control metadata is protected")
	}
	ref := control.Spec.ApplicationRef
	if control.Namespace != api.SystemNamespace || ref.UID == "" || ref.Name == "" || ref.Namespace == "" ||
		control.Name != api.ControlName(ref.UID) {
		return admission.Denied("invalid protected control binding")
	}
	if control.Spec.Intent != api.IntentRunning && control.Spec.Intent != api.IntentStopped {
		return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", "intent"), nil, "running or stopped is required")})
	}
	if req.Operation == admissionv1.Update {
		var before api.ApplicationControl
		if !decodeStrict(req.OldObject.Raw, &before) || !sameMetadata(before.ObjectMeta, control.ObjectMeta) || before.Spec.ApplicationRef != ref {
			return admission.Denied("only control intent may change")
		}
	}
	unavailable := errors.New("application identity unavailable")
	if h.Reader == nil {
		return admission.Errored(http.StatusServiceUnavailable, unavailable)
	}
	var app api.Application
	err := h.Reader.Get(ctx, client.ObjectKey{Namespace: ref.Namespace, Name: ref.Name}, &app)
	if err != nil && !apierrors.IsNotFound(err) {
		return admission.Errored(http.StatusServiceUnavailable, unavailable)
	}
	if err != nil || app.UID != ref.UID || !app.DeletionTimestamp.IsZero() {
		return admission.Denied("current application identity could not be verified")
	}
	return admission.Allowed("")
}
