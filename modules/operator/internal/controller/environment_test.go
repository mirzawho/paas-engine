package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	validation "k8s.io/apimachinery/pkg/util/validation"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

type environmentExpectation struct {
	Value  string
	Secret bool
}
type environmentSource struct{ Kind, Name string }

// TestReconcileEnvironmentSourcesAndIsolatedOverwrite uses only synthetic data.
// Fake-client source wiring and rollout signals do not prove process delivery.
func TestReconcileEnvironmentSourcesAndIsolatedOverwrite(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	input, err := os.ReadFile("../env/testdata/selection-input.json")
	if err != nil {
		t.Fatal(err)
	}
	expectedRaw, err := os.ReadFile("../env/testdata/selection-expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var expectedFixture []struct{ Name, Value, Destination string }
	if err := json.Unmarshal(expectedRaw, &expectedFixture); err != nil {
		t.Fatal(err)
	}
	expected := map[string]environmentExpectation{}
	for _, entry := range expectedFixture {
		expected[entry.Name] = environmentExpectation{Value: entry.Value, Secret: entry.Destination == "Secret"}
	}
	newApplication := func(raw []byte) *paasv1alpha1.Application {
		t.Helper()
		app := &paasv1alpha1.Application{
			TypeMeta:   metav1.TypeMeta{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application"},
			ObjectMeta: metav1.ObjectMeta{Name: "environment-example", Namespace: "example-space", UID: "environment-app-uid", Generation: 1},
			Spec:       paasv1alpha1.ApplicationSpec{Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}},
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &app.Spec.Env); err != nil {
				t.Fatal(err)
			}
		}
		return app
	}
	builder := func(app *paasv1alpha1.Application) *fake.ClientBuilder {
		return fake.NewClientBuilder().WithScheme(scheme).WithObjects(app).WithStatusSubresource(&paasv1alpha1.Application{}, &appsv1.Deployment{})
	}
	reconcile := func(kube client.Client, app *paasv1alpha1.Application) error {
		r := &Reconciler{Client: kube, Scheme: scheme, IngressClassName: "test-class"}
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: app.Namespace, Name: app.Name}})
		return err
	}
	deployment := func(t *testing.T, kube client.Client, app *paasv1alpha1.Application) *appsv1.Deployment {
		t.Helper()
		var list appsv1.DeploymentList
		if err := kube.List(ctx, &list, client.InNamespace(app.Namespace)); err != nil {
			t.Fatal(err)
		}
		var owned []*appsv1.Deployment
		for i := range list.Items {
			owner := metav1.GetControllerOf(&list.Items[i])
			if owner != nil && owner.UID == app.UID {
				owned = append(owned, list.Items[i].DeepCopy())
			}
		}
		if len(owned) != 1 {
			t.Fatalf("got %d Application-owned Deployments; want one", len(owned))
		}
		return owned[0]
	}
	readSource := func(t *testing.T, kube client.Client, namespace string, source environmentSource) client.Object {
		t.Helper()
		var object client.Object
		switch source.Kind {
		case "ConfigMap":
			object = &corev1.ConfigMap{}
		case "Secret":
			object = &corev1.Secret{}
		default:
			t.Fatalf("unexpected source kind %q", source.Kind)
		}
		if err := kube.Get(ctx, client.ObjectKey{Namespace: namespace, Name: source.Name}, object); err != nil {
			t.Fatalf("referenced %s source unavailable: %v", source.Kind, err)
		}
		return object
	}
	inspect := func(t *testing.T, kube client.Client, app *paasv1alpha1.Application, want map[string]environmentExpectation) (*appsv1.Deployment, map[environmentSource]client.Object) {
		t.Helper()
		d := deployment(t, kube, app)
		if len(d.Spec.Template.Spec.Containers) != 1 {
			t.Fatal("expected one application container")
		}
		entries := d.Spec.Template.Spec.Containers[0].Env
		if len(entries) != len(want) {
			t.Fatalf("got %d explicit environment references; want %d selected entries", len(entries), len(want))
		}
		seen := map[string]bool{}
		sources := map[environmentSource]client.Object{}
		for _, entry := range entries {
			target, ok := want[entry.Name]
			if !ok || seen[entry.Name] {
				t.Fatalf("unexpected/duplicate final environment entry %q", entry.Name)
			}
			seen[entry.Name] = true
			if entry.Value != "" || entry.ValueFrom == nil {
				t.Fatal("managed environment entry must use a source reference rather than a literal")
			}
			var source environmentSource
			var key string
			if target.Secret {
				if entry.ValueFrom.SecretKeyRef == nil || entry.ValueFrom.ConfigMapKeyRef != nil {
					t.Fatal("confidential value must come only from SecretKeyRef")
				}
				source = environmentSource{Kind: "Secret", Name: entry.ValueFrom.SecretKeyRef.Name}
				key = entry.ValueFrom.SecretKeyRef.Key
			} else {
				if entry.ValueFrom.ConfigMapKeyRef == nil || entry.ValueFrom.SecretKeyRef != nil {
					t.Fatal("ordinary value must come only from ConfigMapKeyRef")
				}
				source = environmentSource{Kind: "ConfigMap", Name: entry.ValueFrom.ConfigMapKeyRef.Name}
				key = entry.ValueFrom.ConfigMapKeyRef.Key
			}
			if len(source.Name) > 63 || len(validation.IsDNS1123Label(source.Name)) != 0 {
				t.Error("managed source name must be a DNS label no longer than 63 bytes")
			}
			object := readSource(t, kube, app.Namespace, source)
			sources[source] = object
			owner := metav1.GetControllerOf(object)
			if owner == nil || owner.UID != app.UID || owner.Name != app.Name || owner.Kind != "Application" || owner.APIVersion != paasv1alpha1.GroupVersion.String() {
				t.Error("dedicated source does not have this Application as controller owner")
			}
			var value string
			var exists bool
			switch object := object.(type) {
			case *corev1.ConfigMap:
				value, exists = object.Data[key]
			case *corev1.Secret:
				var raw []byte
				raw, exists = object.Data[key]
				value = string(raw)
			}
			if !exists || value != target.Value {
				t.Errorf("selected %s value not present in referenced %s key", entry.Name, source.Kind)
			}
		}
		// Annotation content must not contain confidential plaintext or its direct
		// fingerprint. Rollout identity may use non-secret source metadata instead.
		annotations, _ := json.Marshal([]map[string]string{d.Annotations, d.Spec.Template.Annotations})
		template, _ := json.Marshal(d.Spec.Template)
		for _, entry := range want {
			if !entry.Secret || entry.Value == "" {
				continue
			}
			sum := sha256.Sum256([]byte(entry.Value))
			if strings.Contains(string(template), entry.Value) || strings.Contains(string(annotations), entry.Value) || strings.Contains(string(annotations), hex.EncodeToString(sum[:])) {
				t.Error("template annotation contains confidential value or its fingerprint")
			}
		}
		return d, sources
	}
	// Initial source/reference behavior is the prerequisite for the later race
	// and rollout checks; the target names come from this successful execution.
	app := newApplication(input)
	initial := builder(app).Build()
	if err := reconcile(initial, app); err != nil {
		t.Fatal(err)
	}
	prototype, sources := inspect(t, initial, app, expected)

	t.Run("no environment creates no dedicated sources", func(t *testing.T) {
		current := newApplication(nil)
		kube := builder(current).Build()
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		var cm corev1.ConfigMapList
		var secret corev1.SecretList
		if err := kube.List(ctx, &cm); err != nil {
			t.Fatal(err)
		}
		if err := kube.List(ctx, &secret); err != nil {
			t.Fatal(err)
		}
		if len(cm.Items) != 0 || len(secret.Items) != 0 {
			t.Error("empty environment created unnecessary sources")
		}
		d := deployment(t, kube, current)
		if len(d.Spec.Template.Spec.Containers[0].EnvFrom) != 0 || d.Spec.Template.Annotations[baseVersionAnnotation] != "" {
			t.Error("absent base created a base reference or revision")
		}
	})
	t.Run("versioned preparation retention and completed rollout cleanup", func(t *testing.T) {
		current := newApplication(input)
		preparedBeforeDeployment := false
		kube := builder(current).WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if d, ok := obj.(*appsv1.Deployment); ok {
					for _, container := range d.Spec.Template.Spec.Containers {
						for _, entry := range container.Env {
							if entry.ValueFrom == nil {
								continue
							}
							var source client.Object
							var name string
							if ref := entry.ValueFrom.ConfigMapKeyRef; ref != nil {
								source = &corev1.ConfigMap{}
								name = ref.Name
							}
							if ref := entry.ValueFrom.SecretKeyRef; ref != nil {
								source = &corev1.Secret{}
								name = ref.Name
							}
							if source != nil {
								if err := c.Get(ctx, client.ObjectKey{Namespace: d.Namespace, Name: name}, source); err != nil {
									t.Error("Deployment was connected before its source was prepared")
									return err
								}
							}
						}
					}
					preparedBeforeDeployment = true
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		before, old := inspect(t, kube, current, expected)
		if err := kube.Get(ctx, client.ObjectKeyFromObject(current), current); err != nil {
			t.Fatal(err)
		}
		// Decode replacement input into a fresh slice so omitted fields cannot
		// retain RawMessage values from the previous execution's fixture.
		current.Spec.Env = nil
		if err := json.Unmarshal([]byte(`[{"name":"DUP","value":"public-new","overwrite":false},{"name":"EMPTY","value":"updated","overwrite":false},{"name":"NEW_SECRET","value":"new-confidential-fixture","secret":true}]`), &current.Spec.Env); err != nil {
			t.Fatal(err)
		}
		current.Generation = 2
		if err := kube.Update(ctx, current); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		nextExpected := map[string]environmentExpectation{"DUP": {Value: "public-new"}, "EMPTY": {Value: "updated"}, "NEW_SECRET": {Value: "new-confidential-fixture", Secret: true}}
		after, newSources := inspect(t, kube, current, nextExpected)
		if reflect.DeepEqual(before.Spec.Template, after.Spec.Template) || !preparedBeforeDeployment {
			t.Error("valid environment change did not prepare references and a fresh execution")
		}
		for source := range newSources {
			if _, exists := old[source]; exists {
				t.Error("new execution reused an old versioned source name")
			}
		}
		assertOldPresent := func() {
			t.Helper()
			for source, snapshot := range old {
				actual := readSource(t, kube, current.Namespace, source)
				switch previous := snapshot.(type) {
				case *corev1.ConfigMap:
					if !reflect.DeepEqual(previous.Data, actual.(*corev1.ConfigMap).Data) {
						t.Error("old ConfigMap data changed before old execution retired")
					}
				case *corev1.Secret:
					if !reflect.DeepEqual(previous.Data, actual.(*corev1.Secret).Data) {
						t.Error("old Secret data changed before old execution retired")
					}
				}
			}
		}
		assertOldPresent()
		after.Generation = 41
		if err := kube.Update(ctx, after); err != nil {
			t.Fatal(err)
		}
		after.Status = appsv1.DeploymentStatus{ObservedGeneration: 41, Replicas: 2, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
		if err := kube.Status().Update(ctx, after); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		assertOldPresent()
		if err := kube.Get(ctx, client.ObjectKeyFromObject(after), after); err != nil {
			t.Fatal(err)
		}
		after.Status = appsv1.DeploymentStatus{ObservedGeneration: 40, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
		if err := kube.Status().Update(ctx, after); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		assertOldPresent()
		if err := kube.Get(ctx, client.ObjectKeyFromObject(after), after); err != nil {
			t.Fatal(err)
		}
		after.Status.ObservedGeneration = after.Generation
		if err := kube.Status().Update(ctx, after); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(kube, current); err != nil {
			t.Fatal(err)
		}
		for source := range old {
			var object client.Object
			if source.Kind == "ConfigMap" {
				object = &corev1.ConfigMap{}
			} else {
				object = &corev1.Secret{}
			}
			if err := kube.Get(ctx, client.ObjectKey{Namespace: current.Namespace, Name: source.Name}, object); !apierrors.IsNotFound(err) {
				t.Error("completed observed rollout did not retire an old owned source")
			}
		}
		inspect(t, kube, current, nextExpected)
	})
	for source := range sources {
		t.Run(source.Kind+" ownership conflict", func(t *testing.T) {
			current := newApplication(input)
			objects := []client.Object{prototype.DeepCopy()}
			for other, object := range sources {
				copy := object.DeepCopyObject().(client.Object)
				if other == source {
					copy.SetOwnerReferences(nil)
				}
				objects = append(objects, copy)
			}
			kube := builder(current).WithObjects(objects...).Build()
			before := readSource(t, kube, current.Namespace, source)
			if err := reconcile(kube, current); err == nil {
				t.Error("foreign dedicated source reported success")
			}
			after := readSource(t, kube, current.Namespace, source)
			if !reflect.DeepEqual(before, after) {
				t.Error("foreign dedicated source changed or adopted")
			}
		})
	}
	for _, kind := range []string{"ConfigMap", "Secret"} {
		for _, foreign := range []bool{false, true} {
			name := kind + " create race owned"
			if foreign {
				name = kind + " create race foreign"
			}
			t.Run(name, func(t *testing.T) {
				current := newApplication(input)
				raced, reread := false, false
				var racedObject client.Object
				resourceKind := func(object client.Object) string {
					switch object.(type) {
					case *corev1.ConfigMap:
						return "ConfigMap"
					case *corev1.Secret:
						return "Secret"
					}
					return ""
				}
				kube := builder(current).WithInterceptorFuncs(interceptor.Funcs{
					Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						if raced && resourceKind(obj) == kind && key.Name == racedObject.GetName() {
							reread = true
						}
						return c.Get(ctx, key, obj, opts...)
					},
					Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
						if resourceKind(obj) != kind || raced {
							return c.Create(ctx, obj, opts...)
						}
						racedObject = obj.DeepCopyObject().(client.Object)
						if foreign {
							racedObject.SetOwnerReferences(nil)
						}
						if err := c.Create(ctx, racedObject); err != nil {
							return err
						}
						raced = true
						resourceName := "configmaps"
						if kind == "Secret" {
							resourceName = "secrets"
						}
						return apierrors.NewAlreadyExists(schema.GroupResource{Resource: resourceName}, racedObject.GetName())
					},
				}).Build()
				err := reconcile(kube, current)
				if foreign && err == nil {
					t.Error("foreign source create race was adopted")
				}
				if !foreign && err != nil {
					t.Errorf("legitimately owned source race failed: %v", err)
				}
				if !raced || !reread {
					t.Error("dedicated source create race did not reread ownership")
				}
				if foreign && racedObject != nil {
					actual := racedObject.DeepCopyObject().(client.Object)
					if err := kube.Get(ctx, client.ObjectKeyFromObject(racedObject), actual); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(racedObject, actual) {
						t.Error("foreign raced source changed")
					}
				}
			})
		}
	}
	for consumed, original := range sources {
		t.Run(consumed.Kind+" consumed base stays immutable even when owned", func(t *testing.T) {
			current := newApplication(input)
			current.Generation = 2
			current.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: consumed.Kind, Name: consumed.Name}
			objects := []client.Object{prototype.DeepCopy()}
			for _, object := range sources {
				objects = append(objects, object.DeepCopyObject().(client.Object))
			}
			kube := builder(current).WithObjects(objects...).Build()
			before := readSource(t, kube, current.Namespace, consumed)
			want := map[string]environmentExpectation{}
			for name, entry := range expected {
				want[name] = entry
			}
			switch object := original.(type) {
			case *corev1.ConfigMap:
				for name := range object.Data {
					delete(want, name)
				}
			case *corev1.Secret:
				for name := range object.Data {
					delete(want, name)
				}
			}
			if err := reconcile(kube, current); err != nil {
				t.Fatal(err)
			}
			d, overlay := inspect(t, kube, current, want)
			for source := range overlay {
				if source == consumed {
					t.Error("dedicated overlay collided with the consumed base source")
				}
			}
			d.Generation = 50
			if err := kube.Update(ctx, d); err != nil {
				t.Fatal(err)
			}
			d.Status = appsv1.DeploymentStatus{ObservedGeneration: 50, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
			if err := kube.Status().Update(ctx, d); err != nil {
				t.Fatal(err)
			}
			if err := reconcile(kube, current); err != nil {
				t.Fatal(err)
			}
			after := readSource(t, kube, current.Namespace, consumed)
			if !reflect.DeepEqual(before, after) {
				t.Error("currently consumed base was changed or removed by owned-resource cleanup")
			}
		})
	}
	for _, kind := range []string{"ConfigMap", "Secret"} {
		t.Run(kind+" exact kind and same namespace without fallback", func(t *testing.T) {
			current := newApplication(nil)
			current.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: kind, Name: "shared-local"}
			meta := metav1.ObjectMeta{Name: "shared-local", Namespace: "another-space"}
			var foreign, opposite, local client.Object
			if kind == "ConfigMap" {
				foreign = &corev1.ConfigMap{ObjectMeta: meta, Data: map[string]string{"BASE": "foreign"}}
				opposite = &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: meta.Name, Namespace: current.Namespace}, Data: map[string][]byte{"BASE": []byte("synthetic-opposite")}}
				local = &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: meta.Name, Namespace: current.Namespace}, Data: map[string]string{"BASE": "local"}}
			} else {
				foreign = &corev1.Secret{ObjectMeta: meta, Data: map[string][]byte{"BASE": []byte("synthetic-foreign")}}
				opposite = &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: meta.Name, Namespace: current.Namespace}, Data: map[string]string{"BASE": "opposite"}}
				local = &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: meta.Name, Namespace: current.Namespace}, Data: map[string][]byte{"BASE": []byte("synthetic-local")}}
			}
			kube := builder(current).WithObjects(foreign, opposite).Build()
			snapshots := []client.Object{foreign.DeepCopyObject().(client.Object), opposite.DeepCopyObject().(client.Object)}
			for _, snapshot := range snapshots {
				if err := kube.Get(ctx, client.ObjectKeyFromObject(snapshot), snapshot); err != nil {
					t.Fatal(err)
				}
			}
			if err := reconcile(kube, current); err == nil {
				t.Error("foreign namespace or opposite source kind silently satisfied the base")
			}
			var deployments appsv1.DeploymentList
			if err := kube.List(ctx, &deployments); err != nil || len(deployments.Items) != 0 {
				t.Fatal("missing local source created a fallback execution")
			}
			if err := kube.Create(ctx, local); err != nil {
				t.Fatal(err)
			}
			if err := reconcile(kube, current); err != nil {
				t.Fatal("local exact-kind source did not recover the unchanged Spec")
			}
			d := deployment(t, kube, current)
			from := d.Spec.Template.Spec.Containers[0].EnvFrom
			if len(from) != 1 || (kind == "ConfigMap" && (from[0].ConfigMapRef == nil || from[0].SecretRef != nil || from[0].ConfigMapRef.Name != local.GetName())) || (kind == "Secret" && (from[0].SecretRef == nil || from[0].ConfigMapRef != nil || from[0].SecretRef.Name != local.GetName())) {
				t.Error("recovered base reference does not identify the exact local kind/name")
			}
			for _, snapshot := range snapshots {
				actual := snapshot.DeepCopyObject().(client.Object)
				if err := kube.Get(ctx, client.ObjectKeyFromObject(actual), actual); err != nil || !reflect.DeepEqual(snapshot, actual) {
					t.Error("unused foreign/opposite source was changed")
				}
			}
		})
		t.Run(kind+" base key updates reference replacement and removal", func(t *testing.T) {
			current := newApplication(nil)
			current.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: kind, Name: "base-a"}
			if err := json.Unmarshal([]byte(`[{"name":"SHARED","value":"selected","overwrite":false},{"name":"ADDED","value":"application-added","overwrite":false},{"name":"PRIORITY","value":"application-priority","overwrite":true}]`), &current.Spec.Env); err != nil {
				t.Fatal(err)
			}
			newBase := func(name string) client.Object {
				meta := metav1.ObjectMeta{Name: name, Namespace: current.Namespace, Labels: map[string]string{"example.test/preserve": "base"}}
				if kind == "ConfigMap" {
					return &corev1.ConfigMap{ObjectMeta: meta, Data: map[string]string{"SHARED": "base", "PRIORITY": "base-priority"}}
				}
				return &corev1.Secret{ObjectMeta: meta, Data: map[string][]byte{"SHARED": []byte("base"), "PRIORITY": []byte("synthetic-base-priority")}}
			}
			a, b := newBase("base-a"), newBase("base-b")
			kube := builder(current).WithObjects(a, b).Build()
			readBase := func(object client.Object) client.Object {
				t.Helper()
				copy := object.DeepCopyObject().(client.Object)
				if err := kube.Get(ctx, client.ObjectKeyFromObject(copy), copy); err != nil {
					t.Fatal(err)
				}
				return copy
			}
			snapshotB := readBase(b)
			if err := reconcile(kube, current); err != nil {
				t.Fatal(err)
			}
			want := map[string]environmentExpectation{"ADDED": {Value: "application-added"}, "PRIORITY": {Value: "application-priority"}}
			before, old := inspect(t, kube, current, want)
			a = readBase(a)
			switch object := a.(type) {
			case *corev1.ConfigMap:
				delete(object.Data, "SHARED")
				object.Data["ADDED"] = "external-addition"
			case *corev1.Secret:
				delete(object.Data, "SHARED")
				object.Data["ADDED"] = []byte("synthetic-external-addition")
			}
			if err := kube.Update(ctx, a); err != nil {
				t.Fatal(err)
			}
			snapshotA := readBase(a)
			if err := reconcile(kube, current); err != nil {
				t.Fatal(err)
			}
			want = map[string]environmentExpectation{"SHARED": {Value: "selected"}, "PRIORITY": {Value: "application-priority"}}
			updated, _ := inspect(t, kube, current, want)
			if reflect.DeepEqual(before.Spec.Template, updated.Spec.Template) {
				t.Error("external key/RV change did not update selection and execution")
			}
			for _, reference := range []string{"base-b", ""} {
				if err := kube.Get(ctx, client.ObjectKeyFromObject(current), current); err != nil {
					t.Fatal(err)
				}
				current.Generation++
				current.Spec.BaseEnv = nil
				if reference != "" {
					current.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: kind, Name: reference}
				}
				if err := kube.Update(ctx, current); err != nil {
					t.Fatal(err)
				}
				if err := reconcile(kube, current); err != nil {
					t.Fatal(err)
				}
				want = map[string]environmentExpectation{"ADDED": {Value: "application-added"}, "PRIORITY": {Value: "application-priority"}}
				if reference == "" {
					want["SHARED"] = environmentExpectation{Value: "selected"}
				}
				d, _ := inspect(t, kube, current, want)
				from := d.Spec.Template.Spec.Containers[0].EnvFrom
				if reference == "" {
					if len(from) != 0 || d.Spec.Template.Annotations[baseVersionAnnotation] != "" {
						t.Error("removed base retained a reference or revision")
					}
				} else if len(from) != 1 || (kind == "ConfigMap" && (from[0].ConfigMapRef == nil || from[0].ConfigMapRef.Name != reference)) || (kind == "Secret" && (from[0].SecretRef == nil || from[0].SecretRef.Name != reference)) {
					t.Error("replacement base reference was not applied")
				}
				d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
				if err := kube.Status().Update(ctx, d); err != nil {
					t.Fatal(err)
				}
				if err := reconcile(kube, current); err != nil {
					t.Fatal(err)
				}
			}
			for _, snapshot := range []client.Object{snapshotA, snapshotB} {
				if !reflect.DeepEqual(snapshot, readBase(snapshot)) {
					t.Error("reference changes or cleanup modified an external base")
				}
			}
			for source := range old {
				var object client.Object = &corev1.ConfigMap{}
				if source.Kind == "Secret" {
					object = &corev1.Secret{}
				}
				if err := kube.Get(ctx, client.ObjectKey{Namespace: current.Namespace, Name: source.Name}, object); !apierrors.IsNotFound(err) {
					t.Error("completed reference-change rollout retained an obsolete owned overlay")
				}
			}
		})
		for _, overwrite := range []string{"absent", "false", "true"} {
			t.Run(kind+" base overwrite "+overwrite, func(t *testing.T) {
				current := newApplication(nil)
				current.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: kind, Name: "shared-base"}
				setting := ""
				if overwrite != "absent" {
					setting = `,"overwrite":` + overwrite
				}
				if err := json.Unmarshal([]byte(`[{"name":"APP_MODE","value":"discarded-public","overwrite":true},{"name":"APP_MODE","value":"dedicated-confidential-fixture","secret":true`+setting+`},{"name":"APP_MODE","value":"discarded-public-last","overwrite":true},{"name":"NEW_KEY","value":"new-entry","overwrite":false}]`), &current.Spec.Env); err != nil {
					t.Fatal(err)
				}
				metadata := metav1.ObjectMeta{Name: "shared-base", Namespace: current.Namespace, UID: "base-source-uid", ResourceVersion: "10", Labels: map[string]string{"example.test/shared": "preserve"}, Annotations: map[string]string{"example.test/note": "preserve"}, OwnerReferences: []metav1.OwnerReference{{APIVersion: paasv1alpha1.GroupVersion.String(), Kind: "Application", Name: "base-owner", UID: "base-owner-uid", Controller: boolPointer(true)}}}
				var base client.Object
				envFrom := corev1.EnvFromSource{}
				if kind == "ConfigMap" {
					base = &corev1.ConfigMap{ObjectMeta: metadata, Data: map[string]string{"APP_MODE": "old", "COMMON": "base"}}
					envFrom.ConfigMapRef = &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: base.GetName()}}
				} else {
					base = &corev1.Secret{ObjectMeta: metadata, Data: map[string][]byte{"APP_MODE": []byte("old"), "COMMON": []byte("base")}}
					envFrom.SecretRef = &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: base.GetName()}}
				}
				consumer := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "other-consumer", Namespace: current.Namespace}, Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "other", Image: "nginx:latest", EnvFrom: []corev1.EnvFromSource{envFrom}}}}}}}
				kube := builder(current).WithObjects(base, consumer).Build()
				beforeBase := base.DeepCopyObject().(client.Object)
				if err := kube.Get(ctx, client.ObjectKeyFromObject(base), beforeBase); err != nil {
					t.Fatal(err)
				}
				var beforeConsumer appsv1.Deployment
				if err := kube.Get(ctx, client.ObjectKeyFromObject(consumer), &beforeConsumer); err != nil {
					t.Fatal(err)
				}
				if err := reconcile(kube, current); err != nil {
					t.Fatal(err)
				}
				want := map[string]environmentExpectation{"NEW_KEY": {Value: "new-entry"}}
				if overwrite == "true" {
					want["APP_MODE"] = environmentExpectation{Value: "dedicated-confidential-fixture", Secret: true}
				}
				d, _ := inspect(t, kube, current, want)
				if !reflect.DeepEqual(d.Spec.Template.Spec.Containers[0].EnvFrom, []corev1.EnvFromSource{envFrom}) {
					t.Error("base source was not attached exactly once through EnvFrom")
				}
				afterBase := base.DeepCopyObject().(client.Object)
				if err := kube.Get(ctx, client.ObjectKeyFromObject(base), afterBase); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(beforeBase, afterBase) {
					t.Error("base source data, metadata or ownership changed")
				}
				var afterConsumer appsv1.Deployment
				if err := kube.Get(ctx, client.ObjectKeyFromObject(consumer), &afterConsumer); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(&beforeConsumer, &afterConsumer) {
					t.Error("another base consumer changed")
				}
				annotations := d.Spec.Template.Annotations
				labels := afterBase.GetLabels()
				labels["example.test/revision"] = "changed"
				afterBase.SetLabels(labels)
				if err := kube.Update(ctx, afterBase); err != nil {
					t.Fatal(err)
				}
				if err := reconcile(kube, current); err != nil {
					t.Fatal(err)
				}
				updated, _ := inspect(t, kube, current, want)
				if reflect.DeepEqual(d.Spec.Template, updated.Spec.Template) || reflect.DeepEqual(annotations, updated.Spec.Template.Annotations) {
					t.Error("base resourceVersion change did not trigger a new execution through non-secret metadata")
				}
				if err := kube.Delete(ctx, afterBase); err != nil {
					t.Fatal(err)
				}
				if err := reconcile(kube, current); err == nil {
					t.Error("missing required base source reported success")
				}
				previous := deployment(t, kube, current)
				if !reflect.DeepEqual(updated.Spec.Template, previous.Spec.Template) {
					t.Error("missing base damaged previous Deployment template")
				}
			})
		}
	}
}
