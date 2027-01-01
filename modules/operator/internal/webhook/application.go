// Package webhook enforces the raw admission boundary for the baseline APIs.
package webhook

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/validation"
	admissionv1 "k8s.io/api/admission/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
	kjson "sigs.k8s.io/json"
)

// Handler validates the technical contract after Kubernetes authorization.
type Handler struct{}

func (Handler) Handle(_ context.Context, req admission.Request) admission.Response {
	if req.Resource.Group != api.GroupVersion.Group || req.Resource.Version != api.GroupVersion.Version ||
		req.Resource.Resource != "applications" || req.Namespace == "" {
		return admission.Denied("unsupported admission request")
	}
	switch {
	case req.SubResource == "" && req.Kind == (metav1.GroupVersionKind{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Kind: "Application"}) &&
		(req.Operation == admissionv1.Create || req.Operation == admissionv1.Update):
		return validateApplication(req)
	case req.SubResource == "scale" && req.Kind == (metav1.GroupVersionKind{Group: autoscalingv1.GroupName, Version: "v1", Kind: "Scale"}) && req.Operation == admissionv1.Update:
		return validateScale(req)
	default:
		return admission.Denied("unsupported admission request")
	}
}

func matchesTarget(req admission.Request, obj metav1.Object) bool {
	return obj.GetNamespace() == req.Namespace && (req.Name == "" && req.Operation == admissionv1.Create || obj.GetName() == req.Name && req.Name != "")
}

func validateScale(req admission.Request) admission.Response {
	// Kubernetes serializes an autoscaling/v1 zero count with omitempty.
	// The typed object is authoritative, including when the field is absent.
	var raw struct {
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(req.Object.Raw, &raw); err != nil || raw.Spec == nil {
		return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec"), nil, "expected a Scale spec")})
	}
	if value, present := raw.Spec["replicas"]; present {
		var count int32
		if string(value) == "null" || json.Unmarshal(value, &count) != nil || count < 0 {
			return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec", "replicas"), nil, "expected a nonnegative int32")})
		}
	}
	var scale autoscalingv1.Scale
	if !decodeStrict(req.Object.Raw, &scale) {
		return invalid(req, field.ErrorList{field.Invalid(field.NewPath("spec"), nil, "unknown or invalid Scale field")})
	}
	if !matchesTarget(req, &scale) {
		return admission.Denied("invalid scale request")
	}
	return admission.Allowed("")
}

func invalid(req admission.Request, errs field.ErrorList) admission.Response {
	status := apierrors.NewInvalid(schema.GroupKind{Group: req.Kind.Group, Kind: req.Kind.Kind}, req.Name, errs)
	return admission.Response{AdmissionResponse: admissionv1.AdmissionResponse{Result: &status.ErrStatus}}
}

func decodeStrict(raw []byte, target any) bool {
	if !utf8.Valid(raw) {
		return false
	}
	problems, err := kjson.UnmarshalStrict(raw, target)
	return err == nil && len(problems) == 0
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
	if !matchesTarget(req, &app) {
		return admission.Denied("invalid application identity")
	}
	if errs := validation.Application(app.Spec); len(errs) > 0 {
		return invalid(req, errs)
	}
	return admission.Allowed("")
}
