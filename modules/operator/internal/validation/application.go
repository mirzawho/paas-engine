// Package validation contains the baseline Application semantic rules.
package validation

import (
	"github.com/distribution/reference"
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"net/url"
	"strings"
	"unicode"
)

// Application validates values after structural and raw-presence validation.
// Errors deliberately omit submitted values and parser details.
func Application(spec api.ApplicationSpec) field.ErrorList {
	_, errors := ApplicationResources(spec)
	return errors
}

// ApplicationResources validates the complete spec and returns the parsed per-container quantities.
func ApplicationResources(spec api.ApplicationSpec) (corev1.ResourceRequirements, field.ErrorList) {
	path := field.NewPath("spec")
	var errors field.ErrorList
	resources := corev1.ResourceRequirements{Requests: corev1.ResourceList{}, Limits: corev1.ResourceList{}}
	if spec.Image == "" {
		errors = append(errors, field.Required(path.Child("image"), "image is required"))
	} else if _, err := reference.ParseNormalizedNamed(spec.Image); err != nil {
		errors = append(errors, field.Invalid(path.Child("image"), nil, "invalid image reference"))
	}
	for _, pair := range []struct {
		name, request, limit, floor string
		resourceName                corev1.ResourceName
	}{
		{"cpu", spec.Resources.Requests.CPU, spec.Resources.Limits.CPU, "100m", corev1.ResourceCPU},
		{"memory", spec.Resources.Requests.Memory, spec.Resources.Limits.Memory, "64Mi", corev1.ResourceMemory},
	} {
		requestPath := path.Child("resources", "requests", pair.name)
		limitPath := path.Child("resources", "limits", pair.name)
		request, requestErr := resource.ParseQuantity(pair.request)
		limit, limitErr := resource.ParseQuantity(pair.limit)
		if requestErr == nil {
			resources.Requests[pair.resourceName] = request.DeepCopy()
		}
		if limitErr == nil {
			resources.Limits[pair.resourceName] = limit.DeepCopy()
		}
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
	if spec.Replicas != nil && *spec.Replicas < 0 {
		errors = append(errors, field.Invalid(path.Child("replicas"), nil, "replicas must be nonnegative"))
	}
	if spec.Port != nil && (*spec.Port < 1 || *spec.Port > 65535) {
		errors = append(errors, field.Invalid(path.Child("port"), nil, "port must be between 1 and 65535"))
	}
	if spec.Probe != nil {
		if spec.Port == nil {
			errors = append(errors, field.Required(path.Child("port"), "HTTP probe requires port"))
		}
		for _, item := range []struct {
			name  string
			probe *api.HTTPPathProbe
		}{{"startup", spec.Probe.Startup}, {"readiness", spec.Probe.Readiness}} {
			if item.probe == nil {
				continue
			}
			p := path.Child("probe", item.name)
			value := item.probe.Path
			u, err := url.ParseRequestURI(value)
			if err != nil || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.ContainsAny(value, "?#[]\\") || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 || u == nil || u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || u.EscapedPath() != value {
				errors = append(errors, field.Invalid(p.Child("path"), nil, "absolute HTTP path required"))
			}
		}
	}
	return resources, errors
}
