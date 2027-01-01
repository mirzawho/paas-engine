package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"

	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	owner "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

type ownershipRaceClient struct {
	client.Client
	beforeCreate func()
	beforePatch  func()
	beforeDelete func()
}

func (c *ownershipRaceClient) Create(ctx context.Context, o client.Object, opts ...client.CreateOption) error {
	if c.beforeCreate != nil {
		f := c.beforeCreate
		c.beforeCreate = nil
		f()
	}
	return c.Client.Create(ctx, o, opts...)
}
func (c *ownershipRaceClient) Patch(ctx context.Context, o client.Object, p client.Patch, opts ...client.PatchOption) error {
	if c.beforePatch != nil {
		f := c.beforePatch
		c.beforePatch = nil
		f()
	}
	return c.Client.Patch(ctx, o, p, opts...)
}
func (c *ownershipRaceClient) Delete(ctx context.Context, o client.Object, opts ...client.DeleteOption) error {
	if c.beforeDelete != nil {
		f := c.beforeDelete
		c.beforeDelete = nil
		f()
	}
	return c.Client.Delete(ctx, o, opts...)
}

// Compare canonical JSON of the returned API objects, rather than raw HTTP
// formatting. For a foreign object this includes metadata and resourceVersion.
func snapshot(t *testing.T, obj any) []byte {
	t.Helper()
	data, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOwnershipAPI(t *testing.T) {
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	ctx := t.Context()
	s := runtime.NewScheme()
	_ = api.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	_ = appsv1.AddToScheme(s)
	c, err := client.New(cfg, client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{"project", systemNamespace} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "project", UID: types.UID("first-uid")}}
	proto := func(name string) *corev1.ConfigMap {
		return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "project"}}
	}
	mutate := func(o client.Object) error {
		o.(*corev1.ConfigMap).Data = map[string]string{"managed": "new"}
		return nil
	}
	t.Run("create race foreign", func(t *testing.T) {
		p := proto("collision")
		foreign := proto("collision")
		foreign.Data = map[string]string{"private": "unchanged"}
		foreign.Annotations = map[string]string{"other": "unchanged"}
		race := &ownershipRaceClient{Client: c}
		race.beforeCreate = func() {
			if err := c.Create(ctx, foreign); err != nil {
				t.Fatal(err)
			}
		}
		err := owner.EnsureOwnedChild(ctx, race, c, s, app, p, mutate)
		var collision *owner.OwnershipConflict
		if !errors.As(err, &collision) {
			t.Fatalf("want conflict: %v", err)
		}
		var after corev1.ConfigMap
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &after); err != nil || !bytes.Equal(snapshot(t, foreign), snapshot(t, &after)) {
			t.Fatalf("foreign changed: %v", err)
		}
		var list corev1.ConfigMapList
		if err := c.List(ctx, &list, client.InNamespace("project")); err != nil || len(list.Items) != 1 {
			t.Fatal("alternate child")
		}
	})
	t.Run("patch conflict recomputes", func(t *testing.T) {
		p := proto("patch")
		if err := owner.EnsureOwnedChild(ctx, c, c, s, app, p, mutate); err != nil {
			t.Fatal(err)
		}
		race := &ownershipRaceClient{Client: c}
		var before []byte
		race.beforePatch = func() {
			var x corev1.ConfigMap
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil {
				t.Fatal(err)
			}
			x.Annotations = map[string]string{"other": "preserved", "unrelated": "keep"}
			x.Labels = map[string]string{"external": "preserved"}
			if err := c.Update(ctx, &x); err != nil {
				t.Fatal(err)
			}
			before = snapshot(t, []any{x.Labels, x.Annotations, x.OwnerReferences})
		}
		calls := 0
		err := owner.EnsureOwnedChild(ctx, race, c, s, app, p, func(o client.Object) error {
			calls++
			o.(*corev1.ConfigMap).Data = map[string]string{"managed": "updated"}
			return nil
		})
		if err != nil || calls != 2 {
			t.Fatalf("retry %d: %v", calls, err)
		}
		var x corev1.ConfigMap
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil || !bytes.Equal(before, snapshot(t, []any{x.Labels, x.Annotations, x.OwnerReferences})) || x.Data["managed"] != "updated" {
			t.Fatalf("lost update: %v", err)
		}
	})
	t.Run("delete replacement", func(t *testing.T) {
		p := proto("delete")
		if err := owner.EnsureOwnedChild(ctx, c, c, s, app, p, mutate); err != nil {
			t.Fatal(err)
		}
		race := &ownershipRaceClient{Client: c}
		var before []byte
		race.beforeDelete = func() {
			var x corev1.ConfigMap
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil {
				t.Fatal(err)
			}
			if err := c.Delete(ctx, &x); err != nil {
				t.Fatal(err)
			}
			replacement := proto("delete")
			replacement.Data = map[string]string{"foreign": "keep"}
			if err := c.Create(ctx, replacement); err != nil {
				t.Fatal(err)
			}
			before = snapshot(t, replacement)
		}
		if err := owner.DeleteOwnedChild(ctx, race, c, app, p); !apierrors.IsConflict(err) {
			t.Fatalf("want UID conflict: %v", err)
		}
		var x corev1.ConfigMap
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil || !bytes.Equal(before, snapshot(t, &x)) {
			t.Fatalf("replacement lost: %v", err)
		}
	})

	t.Run("ownership changes before delete", func(t *testing.T) {
		p := proto("reowned")
		if err := owner.EnsureOwnedChild(ctx, c, c, s, app, p, mutate); err != nil {
			t.Fatal(err)
		}
		race := &ownershipRaceClient{Client: c}
		race.beforeDelete = func() {
			var x corev1.ConfigMap
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil {
				t.Fatal(err)
			}
			x.OwnerReferences = nil
			if err := c.Update(ctx, &x); err != nil {
				t.Fatal(err)
			}
		}
		if err := owner.DeleteOwnedChild(ctx, race, c, app, p); !apierrors.IsConflict(err) {
			t.Fatalf("want version conflict: %v", err)
		}
		var x corev1.ConfigMap
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil || len(x.OwnerReferences) != 0 {
			t.Fatalf("foreign object lost: %v", err)
		}
	})
	t.Run("live binding and same-name recreation", func(t *testing.T) {
		data, err := os.ReadFile("../../config/samples/application_minimal.yaml")
		if err != nil {
			t.Fatal(err)
		}
		var live api.Application
		if err := yaml.UnmarshalStrict(data, &live); err != nil {
			t.Fatal(err)
		}
		live.Name = "lifecycle"
		live.Namespace = "project"
		if err := c.Create(ctx, &live); err != nil {
			t.Fatal(err)
		}
		name, err := owner.ResourceName(live.Name, "deployment")
		if err != nil {
			t.Fatal(err)
		}
		child := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: live.Namespace}}
		prepare := func(o client.Object) error {
			d := o.(*appsv1.Deployment)
			labels := owner.SelectorLabels(&live)
			d.Spec.Selector = &metav1.LabelSelector{MatchLabels: labels}
			d.Spec.Template.Labels = labels
			d.Spec.Template.Spec.Containers = []corev1.Container{{Name: "app", Image: "nginx"}}
			return nil
		}
		if err := owner.EnsureOwnedChild(ctx, c, c, s, &live, child, prepare); err != nil {
			t.Fatal(err)
		}
		var original appsv1.Deployment
		if err := c.Get(ctx, client.ObjectKeyFromObject(child), &original); err != nil {
			t.Fatal(err)
		}
		if err := c.Delete(ctx, &live); err != nil {
			t.Fatal(err)
		}
		replacement := live.DeepCopy()
		replacement.ResourceVersion = ""
		replacement.UID = ""
		replacement.CreationTimestamp = metav1.Time{}
		if err := c.Create(ctx, replacement); err != nil {
			t.Fatal(err)
		}
		if replacement.UID == live.UID {
			t.Fatal("reused uid")
		}
		var conflict *owner.OwnershipConflict
		if err := owner.EnsureOwnedChild(ctx, c, c, s, replacement, child, func(o client.Object) error {
			o.(*appsv1.Deployment).Spec.Template.Spec.Containers[0].Image = "nginx:changed"
			return nil
		}); !errors.As(err, &conflict) {
			t.Fatalf("old incarnation update: %v", err)
		}
		if err := owner.DeleteOwnedChild(ctx, c, c, replacement, child); !errors.As(err, &conflict) {
			t.Fatalf("old incarnation delete: %v", err)
		}
		var retained appsv1.Deployment
		if err := c.Get(ctx, client.ObjectKeyFromObject(child), &retained); err != nil || !bytes.Equal(snapshot(t, &retained), snapshot(t, &original)) {
			t.Fatalf("old incarnation child changed: %v", err)
		}
	})
}

func TestOwnershipAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	app := statusApplication("ownership")
	app.Namespace = "admission-test"
	if err := actors.writer.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	name, err := owner.ResourceName(app.Name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	key := client.ObjectKey{Namespace: app.Namespace, Name: name}
	r := owner.ApplicationReconciler{Client: actors.operator, Reader: actors.operator, Protected: func(context.Context) error { return nil }}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	var deployment appsv1.Deployment
	if err := actors.operator.Get(ctx, key, &deployment); err != nil {
		t.Fatal(err)
	}
	if err := owner.VerifyOwned(&deployment, app); err != nil {
		t.Fatal(err)
	}
	ref := metav1.GetControllerOf(&deployment)
	if ref.BlockOwnerDeletion != nil && *ref.BlockOwnerDeletion {
		t.Fatal("unexpected blocking ownership")
	}
	if err := actors.writer.Delete(ctx, app, client.Preconditions{UID: &app.UID}); err != nil {
		t.Fatal(err)
	}
	replacement := statusApplication(app.Name)
	replacement.Namespace = app.Namespace
	if err := actors.writer.Create(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	var conflict *owner.OwnershipConflict
	if _, err := r.Reconcile(ctx, req); !errors.As(err, &conflict) {
		t.Fatalf("expected ownership conflict: %v", err)
	}
	var retained appsv1.Deployment
	if err := actors.operator.Get(ctx, key, &retained); err != nil || !bytes.Equal(snapshot(t, &retained), snapshot(t, &deployment)) {
		t.Fatal("replacement changed old workload", err)
	}
}
