package acceptance

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

// liveAPIErrorSummary is shared by tagged live helpers, but remains test-only
// and has ordinary offline coverage. Never format the error's string value.
func liveAPIErrorSummary(err error) string {
	kind := fmt.Sprintf("%T", err)
	var status apierrors.APIStatus
	if !errors.As(err, &status) {
		return kind
	}
	value := status.Status()
	reason := "Unknown"
	// Reason is supplied by the server, not trusted diagnostic text. Only
	// exact standard values may be emitted; never use Message or Details.
	switch value.Reason {
	case metav1.StatusReasonUnauthorized, metav1.StatusReasonForbidden,
		metav1.StatusReasonNotFound, metav1.StatusReasonAlreadyExists,
		metav1.StatusReasonConflict, metav1.StatusReasonGone,
		metav1.StatusReasonInvalid, metav1.StatusReasonServerTimeout,
		metav1.StatusReasonTimeout, metav1.StatusReasonTooManyRequests,
		metav1.StatusReasonBadRequest, metav1.StatusReasonMethodNotAllowed,
		metav1.StatusReasonNotAcceptable, metav1.StatusReasonRequestEntityTooLarge,
		metav1.StatusReasonUnsupportedMediaType, metav1.StatusReasonInternalError,
		metav1.StatusReasonExpired, metav1.StatusReasonServiceUnavailable:
		reason = string(value.Reason)
	}
	return fmt.Sprintf("%s HTTPCode=%d StatusReason=%s", kind, value.Code, reason)
}

// TestReportLiveAPIFailureStatusWithoutDisclosingValues exercises real
// Kubernetes APIStatus errors entirely in memory. No API client is constructed.
func TestReportLiveAPIFailureStatusWithoutDisclosingValues(t *testing.T) {
	const (
		message = "SYNTHETIC_PRIVATE_MESSAGE"
		name    = "SYNTHETIC_PRIVATE_OBJECT"
		detail  = "SYNTHETIC_PRIVATE_DETAIL"
		address = "https://synthetic.invalid/private?token=SYNTHETIC_TOKEN"
		wrapper = "SYNTHETIC_PRIVATE_WRAPPER"
	)
	sensitive := []string{message, name, detail, address, "SYNTHETIC_TOKEN", wrapper}
	assertSummary := func(t *testing.T, err error, expected string) {
		t.Helper()
		got := liveAPIErrorSummary(err)
		if got != expected {
			t.Error("summary differs from the exact safe type/code/reason contract")
		}
		for _, marker := range sensitive {
			if strings.Contains(got, marker) {
				t.Error("summary disclosed a synthetic sensitive value")
			}
		}
	}
	for _, tc := range []struct {
		name   string
		code   int32
		reason metav1.StatusReason
	}{
		{"conflict", 409, metav1.StatusReasonConflict},
		{"forbidden", 403, metav1.StatusReasonForbidden},
		{"invalid", 422, metav1.StatusReasonInvalid},
		{"internal-error", 500, metav1.StatusReasonInternalError},
		{"timeout", 504, metav1.StatusReasonTimeout},
		{"server-timeout", 504, metav1.StatusReasonServerTimeout},
		{"unauthorized", 401, metav1.StatusReasonUnauthorized},
		{"not-found", 404, metav1.StatusReasonNotFound},
		{"already-exists", 409, metav1.StatusReasonAlreadyExists},
		{"gone", 410, metav1.StatusReasonGone},
		{"expired", 410, metav1.StatusReasonExpired},
		{"bad-request", 400, metav1.StatusReasonBadRequest},
		{"too-many-requests", 429, metav1.StatusReasonTooManyRequests},
		{"method-not-allowed", 405, metav1.StatusReasonMethodNotAllowed},
		{"not-acceptable", 406, metav1.StatusReasonNotAcceptable},
		{"entity-too-large", 413, metav1.StatusReasonRequestEntityTooLarge},
		{"unsupported-media", 415, metav1.StatusReasonUnsupportedMediaType},
		{"unavailable", 503, metav1.StatusReasonServiceUnavailable},
		{"unknown-reason", 500, metav1.StatusReason("Conflict " + address + " " + detail)},
		{"empty-reason", 500, metav1.StatusReasonUnknown},
	} {
		for _, wrapped := range []bool{false, true} {
			variant := "direct"
			if wrapped {
				variant = "wrapped"
			}
			t.Run(tc.name+"/"+variant, func(t *testing.T) {
				var err error = &apierrors.StatusError{ErrStatus: metav1.Status{
					Status: metav1.StatusFailure, Code: tc.code, Reason: tc.reason,
					Message: message + " " + address,
					Details: &metav1.StatusDetails{Name: name, Group: detail, Kind: detail, UID: types.UID(detail),
						Causes:            []metav1.StatusCause{{Type: metav1.CauseType(detail), Field: detail, Message: message}},
						RetryAfterSeconds: 17},
				}}
				if wrapped {
					err = fmt.Errorf("%s: %w", wrapper, err)
				}
				reason := string(tc.reason)
				if tc.name == "unknown-reason" || tc.name == "empty-reason" {
					reason = "Unknown"
				}
				assertSummary(t, err, fmt.Sprintf("%T HTTPCode=%d StatusReason=%s", err, tc.code, reason))
			})
		}
	}
	t.Run("constructor conflict through multiple wrappers", func(t *testing.T) {
		err := apierrors.NewConflict(schema.GroupResource{Group: detail, Resource: detail}, name, errors.New(message))
		wrapped := fmt.Errorf("%s: %w", wrapper, fmt.Errorf("%s: %w", address, err))
		assertSummary(t, wrapped, fmt.Sprintf("%T HTTPCode=409 StatusReason=Conflict", wrapped))
	})
	for _, err := range []error{
		nil,
		errors.New(message + " " + address),
		&url.Error{Op: "Patch", URL: address, Err: errors.New(message)},
		fmt.Errorf("%s: %w", wrapper, errors.New(message)),
		liveDiagnosticOpaqueError{},
	} {
		t.Run(fmt.Sprintf("type-only/%T", err), func(t *testing.T) {
			assertSummary(t, err, fmt.Sprintf("%T", err))
		})
	}
}

// A formatter must not invoke Error(), even on an unfamiliar transport error.
type liveDiagnosticOpaqueError struct{}

func (liveDiagnosticOpaqueError) Error() string {
	panic("diagnostic formatter must not invoke Error")
}
