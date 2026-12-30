package integration

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Exercise the real handler and serving trust on a disposable API server.
func TestApplicationAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	c := actors.writer
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "admission-test"}, Spec: api.ApplicationSpec{
		Image: "nginx:example-missing-tag", Resources: api.Resources{Requests: api.Quantities{CPU: "0.1", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}},
	}}
	if err := actors.provisioner.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	original := app.DeepCopy()
	paths := map[string]string{
		"cpu below minimum": "spec.resources.requests.cpu", "memory below minimum": "spec.resources.requests.memory", "invalid quantity": "spec.resources.requests.memory",
		"invalid image": "spec.image", "inverted": "spec.resources.limits.cpu",
		"null port": "spec.port", "future field": "spec", "lifecycle": "spec", "removed classifier": "spec", "fractional port": "spec.port", "string port": "spec.port",
	}
	checkInvalid := func(t *testing.T, err error, path string) {
		t.Helper()
		if !apierrors.IsInvalid(err) {
			t.Fatalf("expected invalid %s, got %v", path, err)
		}
		status, ok := err.(apierrors.APIStatus)
		if !ok || status.Status().Details == nil {
			t.Fatalf("missing field details for %s: %v", path, err)
		}
		for _, cause := range status.Status().Details.Causes {
			if cause.Field == path {
				return
			}
		}
		t.Fatalf("expected field %s: %v", path, err)
	}
	cases := map[string]func(*unstructured.Unstructured){
		"cpu below minimum": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "99m", "spec", "resources", "requests", "cpu")
		},
		"memory below minimum": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "63Mi", "spec", "resources", "requests", "memory")
		},
		"invalid quantity": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "secret-invalid", "spec", "resources", "requests", "memory")
		},
		"invalid image": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "invalid image", "spec", "image")
		},
		"inverted": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "99m", "spec", "resources", "limits", "cpu")
		},
		"null port": func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, nil, "spec", "port") },
		"lifecycle": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "running", "spec", "state")
		},
		"removed classifier": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, []any{map[string]any{"name": "K", "secret": true, "value": "secret-invalid"}}, "spec", "env")
		},
		"future field":    func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, nil, "spec", "future") },
		"fractional port": func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, 80.5, "spec", "port") },
		"string port":     func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, "80", "spec", "port") },
	}
	for _, group := range []string{"requests", "limits"} {
		for _, quantity := range []string{"cpu", "memory"} {
			path := []string{"spec", "resources", group, quantity}
			field := strings.Join(path, ".")
			paths["missing "+field] = field
			cases["missing "+field] = func(o *unstructured.Unstructured) { unstructured.RemoveNestedField(o.Object, path...) }
			paths["null "+field] = field
			cases["null "+field] = func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, nil, path...) }
		}
	}
	paths["inverted memory"] = "spec.resources.limits.memory"
	cases["inverted memory"] = func(o *unstructured.Unstructured) {
		_ = unstructured.SetNestedField(o.Object, "63Mi", "spec", "resources", "limits", "memory")
	}
	for _, key := range []string{"CPU", "extra"} {
		paths["nested "+key] = "spec"
		cases["nested "+key] = func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "secret-invalid", "spec", "resources", "requests", key)
		}
	}
	paths["null probe"] = "spec.probe"
	cases["null probe"] = func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, nil, "spec", "probe") }
	for name, value := range map[string]any{
		"null": nil, "zero": int64(0), "negative": int64(-1), "fractional": 1.5,
		"string": "3", "boolean": true, "overflow": int64(2147483648),
	} {
		paths[name+" replicas"] = "spec.replicas"
		cases[name+" replicas"] = func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, value, "spec", "replicas")
		}
	}
	for _, key := range []string{"enabled", "paused", "suspend", "suspended", "running", "stopped", "strategy", "registrySecret", "domain", "envFrom"} {
		paths[key] = "spec"
		cases[key] = func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, nil, "spec", key) }
	}
	for key, value := range map[string]any{
		"securityContext": map[string]any{"privileged": true}, "serviceAccountName": "powerful",
		"hostNetwork": true, "hostPID": true, "hostIPC": true,
		"volumes":    []any{map[string]any{"name": "host", "hostPath": map[string]any{"path": "/"}}},
		"containers": []any{map[string]any{"name": "extra", "image": "nginx"}},
		"ports":      []any{map[string]any{"hostPort": int64(80)}},
		"podSpec":    map[string]any{"hostNetwork": true},
	} {
		paths[key] = "spec"
		cases[key] = func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, value, "spec", key) }
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			obj := &unstructured.Unstructured{}
			obj.SetGroupVersionKind(api.GroupVersion.WithKind("Application"))
			if err := c.Get(ctx, client.ObjectKeyFromObject(app), obj); err != nil {
				t.Fatal(err)
			}
			mutate(obj)
			err := c.Update(ctx, obj)
			checkInvalid(t, err, paths[name])
			if name == "securityContext" || name == "serviceAccountName" || name == "hostNetwork" || name == "hostPID" || name == "hostIPC" || name == "volumes" || name == "containers" || name == "ports" || name == "podSpec" {
				patch, marshalErr := json.Marshal(map[string]any{"spec": obj.Object["spec"]})
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				checkInvalid(t, c.Patch(ctx, obj, client.RawPatch(types.MergePatchType, patch)), "spec")
			}
			if strings.Contains(err.Error(), "secret-invalid") {
				t.Fatal("submitted value leaked")
			}
			obj.Object["metadata"] = map[string]any{"name": "invalid-create", "namespace": app.Namespace}
			delete(obj.Object, "status")
			err = actors.provisioner.Create(ctx, obj)
			checkInvalid(t, err, paths[name])
			if strings.Contains(err.Error(), "secret-invalid") {
				t.Fatal("submitted value leaked on create")
			}
			var got api.Application
			if err := c.Get(ctx, client.ObjectKeyFromObject(app), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Spec, original.Spec) || got.Generation != original.Generation {
				t.Fatal("rejected update changed stored object")
			}
		})
	}
	app.Status.ObservedGeneration = app.Generation
	if err := actors.admin.Status().Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Image = "nginx:stable"
	replicas := int32(2147483647)
	app.Spec.Replicas = &replicas
	if err := c.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	var stored api.Application
	if err := c.Get(ctx, client.ObjectKeyFromObject(app), &stored); err != nil || stored.Spec.Replicas == nil || *stored.Spec.Replicas != replicas {
		t.Fatal("maximum replica count was not stored", err)
	}
	if app.Status.ObservedGeneration != original.Generation || app.Generation != original.Generation+1 {
		t.Fatal("configuration update changed status or failed to advance generation")
	}
	checkWriterBoundaries(t, ctx, actors, app)
}

func TestApplicationProbeAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	port := int32(80)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: "admission-test"}, Spec: api.ApplicationSpec{Image: "nginx", Port: &port, Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}, Probe: &api.ProbeSpec{Startup: &api.HTTPPathProbe{Path: "/"}, Readiness: &api.HTTPPathProbe{Path: "/ready"}}}}
	if err := actors.provisioner.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	original := app.DeepCopy()
	for name, change := range map[string]func(*unstructured.Unstructured){
		"missing port": func(o *unstructured.Unstructured) { unstructured.RemoveNestedField(o.Object, "spec", "port") },
		"null probe":   func(o *unstructured.Unstructured) { _ = unstructured.SetNestedField(o.Object, nil, "spec", "probe") },
		"null startup": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, nil, "spec", "probe", "startup")
		},
		"null path": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, nil, "spec", "probe", "readiness", "path")
		},
		"empty path": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "", "spec", "probe", "readiness", "path")
		},
		"numeric path": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, int64(12), "spec", "probe", "readiness", "path")
		},
		"raw brackets": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "/health[ready]", "spec", "probe", "readiness", "path")
		},
		"unescaped path": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "/health|ready", "spec", "probe", "readiness", "path")
		},
		"external URL": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "http://example.com/", "spec", "probe", "readiness", "path")
		},
		"raw exec": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, map[string]any{"command": []any{"true"}}, "spec", "probe", "startup", "exec")
		},
		"raw timing": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, int64(1), "spec", "probe", "readiness", "periodSeconds")
		},
		"raw tcp": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, map[string]any{"port": int64(80)}, "spec", "probe", "readiness", "tcpSocket")
		},
		"raw headers": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, []any{map[string]any{"name": "x", "value": "y"}}, "spec", "probe", "readiness", "httpHeaders")
		},
		"missing path": func(o *unstructured.Unstructured) {
			unstructured.RemoveNestedField(o.Object, "spec", "probe", "startup", "path")
		},
		"non-object probe": func(o *unstructured.Unstructured) {
			_ = unstructured.SetNestedField(o.Object, "invalid", "spec", "probe")
		},
	} {
		t.Run(name, func(t *testing.T) {
			obj := &unstructured.Unstructured{}
			obj.SetGroupVersionKind(api.GroupVersion.WithKind("Application"))
			if err := actors.writer.Get(ctx, client.ObjectKeyFromObject(app), obj); err != nil {
				t.Fatal(err)
			}
			change(obj)
			err := actors.writer.Update(ctx, obj)
			if !apierrors.IsInvalid(err) {
				t.Fatalf("expected invalid input, got %v", err)
			}
			status, ok := err.(apierrors.APIStatus)
			if !ok || status.Status().Details == nil {
				t.Fatal("expected field rejection")
			}
			var matched bool
			for _, cause := range status.Status().Details.Causes {
				if cause.Field == "spec" || cause.Field == "spec.port" || strings.HasPrefix(cause.Field, "spec.probe") {
					matched = true
				}
			}
			if !matched {
				t.Fatalf("unexpected field rejection: %v", err)
			}
			var current api.Application
			if err := actors.writer.Get(ctx, client.ObjectKeyFromObject(app), &current); err != nil || current.Generation != original.Generation || !reflect.DeepEqual(current.Spec, original.Spec) {
				t.Fatal("invalid update changed stored spec", err)
			}
		})
	}
	app.Spec.Probe.Readiness.Path = "/health%5Bready%5D"
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal("escaped path rejected", err)
	}
	app.Spec.Probe = nil
	app.Spec.Port = nil
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal("valid removal rejected", err)
	}
	var got api.Application
	if err := actors.writer.Get(ctx, client.ObjectKeyFromObject(app), &got); err != nil || got.Spec.Probe != nil || got.Spec.Port != nil {
		t.Fatal("probe removal not stored", err)
	}
}
