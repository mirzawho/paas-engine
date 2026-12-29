package validation

import (
	"reflect"
	"strings"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
)

func TestApplication(t *testing.T) {
	valid := api.ApplicationSpec{Image: "nginx:example-missing-tag", Resources: api.Resources{
		Requests: api.Quantities{CPU: "100m", Memory: "64Mi"},
		Limits:   api.Quantities{CPU: "100m", Memory: "64Mi"},
	}}
	port := int32(65535)
	for _, tc := range []struct {
		name   string
		change func(*api.ApplicationSpec)
		path   string
	}{
		{"minimum", func(*api.ApplicationSpec) {}, ""},
		{"equivalent cpu", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "0.1" }, ""},
		{"maximum port", func(s *api.ApplicationSpec) { s.Port = &port }, ""},
		{"cpu below minimum", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "99m" }, "spec.resources.requests.cpu"},
		{"memory below minimum", func(s *api.ApplicationSpec) { s.Resources.Requests.Memory = "63Mi" }, "spec.resources.requests.memory"},
		{"invalid quantity", func(s *api.ApplicationSpec) { s.Resources.Requests.Memory = "secret-invalid-suffix" }, "spec.resources.requests.memory"},
		{"inverted cpu", func(s *api.ApplicationSpec) { s.Resources.Limits.CPU = "99m" }, "spec.resources.limits.cpu"},
		{"zero limit", func(s *api.ApplicationSpec) { s.Resources.Limits.Memory = "0" }, "spec.resources.limits.memory"},
		{"invalid image", func(s *api.ApplicationSpec) { s.Image = "secret invalid image" }, "spec.image"},
		{"empty image", func(s *api.ApplicationSpec) { s.Image = "" }, "spec.image"},
		{"invalid port", func(s *api.ApplicationSpec) { p := int32(0); s.Port = &p }, "spec.port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := valid
			tc.change(&spec)
			errs := Application(spec)
			if tc.path == "" && len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if tc.path != "" && (len(errs) == 0 || errs[0].Field != tc.path) {
				t.Fatalf("expected %s, got %v", tc.path, errs)
			}
			if len(errs) != 0 && strings.Contains(errs.ToAggregate().Error(), "secret") {
				t.Fatal("submitted value leaked")
			}
		})
	}
}

// A spec extension must update the semantic checks and their boundary cases.
// Preservation at the CRD level alone must never silently enable a field.
func TestValidatedSpecFields(t *testing.T) {
	for typ, fields := range map[reflect.Type][]string{
		reflect.TypeOf(api.ApplicationSpec{}): {"Image", "Resources", "Port"},
		reflect.TypeOf(api.Resources{}):       {"Requests", "Limits"},
		reflect.TypeOf(api.Quantities{}):      {"CPU", "Memory"},
	} {
		if typ.NumField() != len(fields) {
			t.Fatalf("update validation and its tests for %s", typ)
		}
		for _, name := range fields {
			if _, ok := typ.FieldByName(name); !ok {
				t.Fatalf("update validation and its tests for %s.%s", typ, name)
			}
		}
	}
}
