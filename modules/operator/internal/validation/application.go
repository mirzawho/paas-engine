// Package validation contains the baseline Application semantic rules.
package validation

import (
	"github.com/distribution/reference"
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

// Application validates values after structural and raw-presence validation.
// Errors deliberately omit submitted values and parser details.
func Application(spec api.ApplicationSpec) field.ErrorList {
	path := field.NewPath("spec")
	var errors field.ErrorList
	if spec.Image == "" {
		errors = append(errors, field.Required(path.Child("image"), "image is required"))
	} else if _, err := reference.ParseNormalizedNamed(spec.Image); err != nil {
		errors = append(errors, field.Invalid(path.Child("image"), nil, "invalid image reference"))
	}
	for _, pair := range []struct {
		name, request, limit, floor string
	}{
		{"cpu", spec.Resources.Requests.CPU, spec.Resources.Limits.CPU, "100m"},
		{"memory", spec.Resources.Requests.Memory, spec.Resources.Limits.Memory, "64Mi"},
	} {
		requestPath := path.Child("resources", "requests", pair.name)
		limitPath := path.Child("resources", "limits", pair.name)
		request, requestErr := resource.ParseQuantity(pair.request)
		limit, limitErr := resource.ParseQuantity(pair.limit)
		if requestErr != nil {
			errors = append(errors, field.Invalid(requestPath, nil, "invalid quantity"))
		} else if request.Cmp(resource.MustParse(pair.floor)) < 0 {
			errors = append(errors, field.Invalid(requestPath, nil, "below minimum request"))
		}
		if limitErr != nil {
			errors = append(errors, field.Invalid(limitPath, nil, "invalid quantity"))
		} else if limit.Sign() <= 0 {
			errors = append(errors, field.Invalid(limitPath, nil, "limit must be positive"))
		} else if requestErr == nil && request.Cmp(limit) > 0 {
			errors = append(errors, field.Invalid(limitPath, nil, "limit must cover request"))
		}
	}
	if spec.Port != nil && (*spec.Port < 1 || *spec.Port > 65535) {
		errors = append(errors, field.Invalid(path.Child("port"), nil, "port must be between 1 and 65535"))
	}
	return errors
}
