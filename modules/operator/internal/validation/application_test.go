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
		{"maximum replicas", func(s *api.ApplicationSpec) { n := int32(2147483647); s.Replicas = &n }, ""},
		{"zero replicas", func(s *api.ApplicationSpec) { n := int32(0); s.Replicas = &n }, "spec.replicas"},
		{"negative replicas", func(s *api.ApplicationSpec) { n := int32(-1); s.Replicas = &n }, "spec.replicas"},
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
		reflect.TypeOf(api.ApplicationSpec{}): {"Image", "Resources", "Replicas", "Port", "Probe"},
		reflect.TypeOf(api.ProbeSpec{}):       {"Startup", "Readiness"},
		reflect.TypeOf(api.HTTPPathProbe{}):   {"Path"},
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

func TestResources(t *testing.T) {
	base := api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"}}}
	for _, tc := range []struct {
		name   string
		change func(*api.ApplicationSpec)
		path   string
	}{
		{"equal", func(s *api.ApplicationSpec) { s.Resources.Limits = s.Resources.Requests }, ""},
		{"decimal memory", func(s *api.ApplicationSpec) {
			s.Resources.Requests.Memory = "512M"
			s.Resources.Limits.Memory = "512Mi"
		}, ""},
		{"binary exceeds decimal", func(s *api.ApplicationSpec) {
			s.Resources.Requests.Memory = "512Mi"
			s.Resources.Limits.Memory = "512M"
		}, "spec.resources.limits.memory"},
		{"invalid suffix", func(s *api.ApplicationSpec) { s.Resources.Requests.Memory = "512MB" }, "spec.resources.requests.memory"},
		{"large", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "1000000"; s.Resources.Limits.CPU = "1000001" }, ""},
		{"missing limit", func(s *api.ApplicationSpec) { s.Resources.Limits.CPU = "" }, "spec.resources.limits.cpu"},
		{"negative", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "-1" }, "spec.resources.requests.cpu"},
		{"zero", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "0" }, "spec.resources.requests.cpu"},
		{"cpu floor", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "99m" }, "spec.resources.requests.cpu"},
		{"memory floor", func(s *api.ApplicationSpec) { s.Resources.Requests.Memory = "63Mi" }, "spec.resources.requests.memory"},
		{"equivalent", func(s *api.ApplicationSpec) { s.Resources.Requests.CPU = "0.1" }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := base
			tc.change(&spec)
			_, errs := ApplicationResources(spec)
			if tc.path == "" && len(errs) != 0 {
				t.Fatal(errs)
			}
			if tc.path != "" && (len(errs) == 0 || errs[0].Field != tc.path) {
				t.Fatalf("want %s, got %v", tc.path, errs)
			}
		})
	}
}

func TestProbePaths(t *testing.T) {
	port := int32(80)
	base := api.ApplicationSpec{Image: "nginx", Port: &port, Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}
	for _, tc := range []struct {
		path  string
		valid bool
	}{{"/", true}, {"/health/ready", true}, {"/a%20b", true}, {"/ready%7Cok", true}, {"/ready%5Bx%5D", true}, {"/ready[x]", false}, {"/ready|ok", false}, {"/x<y", false}, {"", false}, {"health", false}, {"https://example.com/", false}, {"//example.com/a", false}, {"/foo?x=y", false}, {"/foo#bar", false}, {"/%zz", false}, {"/a b", false}} {
		t.Run(tc.path, func(t *testing.T) {
			s := base
			s.Probe = &api.ProbeSpec{Readiness: &api.HTTPPathProbe{Path: tc.path}}
			if got := len(Application(s)) == 0; got != tc.valid {
				t.Fatalf("valid=%v", got)
			}
		})
	}
	base.Probe = &api.ProbeSpec{Startup: &api.HTTPPathProbe{Path: "/"}}
	base.Port = nil
	if len(Application(base)) == 0 {
		t.Fatal("missing port accepted")
	}
}
