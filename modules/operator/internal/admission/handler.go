package admission

import (
	"context"

	admissionv1 "k8s.io/api/admission/v1"
	ctrladmission "sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// Handler rejects invalid Application input before persistence.
type Handler struct{}

func (h *Handler) Handle(ctx context.Context, request ctrladmission.Request) ctrladmission.Response {
	if request.Operation == admissionv1.Create || request.Operation == admissionv1.Update {
		if err := ValidateApplication(request.Object.Raw); err != nil {
			return ctrladmission.Denied(err.Error())
		}
	}
	return ctrladmission.Allowed("")
}
