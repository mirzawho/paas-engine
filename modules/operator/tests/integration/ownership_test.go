package integration

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sigs.k8s.io/yaml"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	owner "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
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

func TestOwnershipAPI(t *testing.T) {
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	ctx := t.Context()
	s := runtime.NewScheme()
	_ = api.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	c, err := client.New(cfg, client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{"project", api.SystemNamespace} {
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
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &after); err != nil || !reflect.DeepEqual(foreign, &after) {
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
		race.beforePatch = func() {
			var x corev1.ConfigMap
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil {
				t.Fatal(err)
			}
			x.Annotations = map[string]string{"other": "preserved"}
			if err := c.Update(ctx, &x); err != nil {
				t.Fatal(err)
			}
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
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil || x.Annotations["other"] != "preserved" || x.Data["managed"] != "updated" {
			t.Fatalf("lost update: %v", err)
		}
	})
	t.Run("delete replacement", func(t *testing.T) {
		p := proto("delete")
		if err := owner.EnsureOwnedChild(ctx, c, c, s, app, p, mutate); err != nil {
			t.Fatal(err)
		}
		race := &ownershipRaceClient{Client: c}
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
		}
		if err := owner.DeleteOwnedChild(ctx, race, c, app, p); !apierrors.IsConflict(err) {
			t.Fatalf("want UID conflict: %v", err)
		}
		var x corev1.ConfigMap
		if err := c.Get(ctx, client.ObjectKeyFromObject(p), &x); err != nil || x.Data["foreign"] != "keep" {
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
		ref := api.ApplicationReference{Name: live.Name, Namespace: live.Namespace, UID: live.UID}
		ctl := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(ref.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
		if err := c.Create(ctx, ctl); err != nil {
			t.Fatal(err)
		}
		if err := owner.CleanupOrphanControl(ctx, c, c, ctl.Name); err != nil {
			t.Fatal(err)
		}
		var observed api.ApplicationControl
		if err := c.Get(ctx, client.ObjectKeyFromObject(ctl), &observed); err != nil {
			t.Fatal("live control deleted", err)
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
		if replacement.UID == ref.UID {
			t.Fatal("reused uid")
		}
		if err := owner.CleanupOrphanControl(ctx, c, c, ctl.Name); err != nil {
			t.Fatal(err)
		}
		if err := c.Get(ctx, client.ObjectKeyFromObject(ctl), &observed); !apierrors.IsNotFound(err) {
			t.Fatalf("old control remains: %v", err)
		}
	})
	t.Run("replaced control remains", func(t *testing.T) {
		ref := api.ApplicationReference{Name: "gone2", Namespace: "project", UID: "old2"}
		ctl := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(ref.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
		if err := c.Create(ctx, ctl); err != nil {
			t.Fatal(err)
		}
		race := &ownershipRaceClient{Client: c}
		race.beforeDelete = func() {
			var x api.ApplicationControl
			if err := c.Get(ctx, client.ObjectKeyFromObject(ctl), &x); err != nil {
				t.Fatal(err)
			}
			if err := c.Delete(ctx, &x); err != nil {
				t.Fatal(err)
			}
			replacement := ctl.DeepCopy()
			replacement.UID = ""
			replacement.ResourceVersion = ""
			replacement.CreationTimestamp = metav1.Time{}
			if err := c.Create(ctx, replacement); err != nil {
				t.Fatal(err)
			}
		}
		if err := owner.CleanupOrphanControl(ctx, race, c, ctl.Name); !apierrors.IsConflict(err) {
			t.Fatalf("want UID conflict: %v", err)
		}
		var x api.ApplicationControl
		if err := c.Get(ctx, client.ObjectKeyFromObject(ctl), &x); err != nil || x.UID == ctl.UID {
			t.Fatalf("replacement lost: %v", err)
		}
	})
	t.Run("orphan cleanup replacement and retry", func(t *testing.T) {
		ref := api.ApplicationReference{Name: "gone", Namespace: "project", UID: "old"}
		ctl := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(ref.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
		if err := c.Create(ctx, ctl); err != nil {
			t.Fatal(err)
		}
		race := &ownershipRaceClient{Client: c}
		race.beforeDelete = func() {
			var x api.ApplicationControl
			if err := c.Get(ctx, client.ObjectKeyFromObject(ctl), &x); err != nil {
				t.Fatal(err)
			}
			x.Spec.Intent = api.IntentRunning
			if err := c.Update(ctx, &x); err != nil {
				t.Fatal(err)
			}
		}
		if err := owner.CleanupOrphanControl(ctx, race, c, ctl.Name); !apierrors.IsConflict(err) {
			t.Fatalf("want resourceVersion conflict: %v", err)
		}
		if err := owner.CleanupOrphanControl(ctx, c, c, ctl.Name); err != nil {
			t.Fatal(err)
		}
		var x api.ApplicationControl
		if err := c.Get(ctx, client.ObjectKeyFromObject(ctl), &x); !apierrors.IsNotFound(err) {
			t.Fatalf("orphan remains: %v", err)
		}
	})
}

// Exercise actual RBAC identities and the fail-closed admission fixture separately
// from the administrative API race tests.
func TestOwnershipProtectedControl(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	data, err := os.ReadFile("../../config/samples/application_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var app api.Application
	if err := yaml.UnmarshalStrict(data, &app); err != nil {
		t.Fatal(err)
	}
	app.Name = "cleanup"
	app.Namespace = "admission-test"
	if err := actors.provisioner.Create(ctx, &app); err != nil {
		t.Fatal(err)
	}
	ref := api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(ref.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
	if err := actors.provisioner.Create(ctx, control); err != nil {
		t.Fatal(err)
	}
	if err := actors.provisioner.Delete(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := owner.CleanupOrphanControl(ctx, actors.manager, actors.admin, control.Name); !apierrors.IsForbidden(err) {
		t.Fatalf("management delete should be forbidden: %v", err)
	}
	if err := owner.CleanupOrphanControl(ctx, actors.operator, actors.operator, control.Name); err != nil {
		t.Fatalf("operator cleanup: %v", err)
	}
	var after api.ApplicationControl
	if err := actors.admin.Get(ctx, client.ObjectKeyFromObject(control), &after); !apierrors.IsNotFound(err) {
		t.Fatalf("orphan remains: %v", err)
	}
	t.Log("management deletion denied; operator identity read the binding and deleted the proven orphan")
}
