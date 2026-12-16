package controller

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// TestPrepareTargetNamespacesWithoutAdoption checks bootstrap only. Fake-client
// permission failures are not evidence of actual ServiceAccount authorization.
func TestPrepareTargetNamespacesWithoutAdoption(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	const target = "bootstrap-example"
	key := client.ObjectKey{Name: target}
	foreign := func() *corev1.Namespace {
		return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: target, Labels: map[string]string{"example.test/team": "another"},
			Annotations:     map[string]string{"example.test/note": "preserve"},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "example.test/v1", Kind: "Team", Name: "another", UID: "team-uid"}},
		}, Status: corev1.NamespaceStatus{Phase: corev1.NamespaceActive}}
	}
	t.Run("missing created without owner and repeated preparation writes nothing", func(t *testing.T) {
		creates, writes := 0, 0
		kube := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				creates++
				return c.Create(ctx, obj, opts...)
			},
			Update: func(context.Context, client.WithWatch, client.Object, ...client.UpdateOption) error {
				writes++
				return errors.New("unexpected namespace update")
			},
			Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
				writes++
				return errors.New("unexpected namespace patch")
			},
			Delete: func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error {
				writes++
				return errors.New("unexpected namespace deletion")
			},
		}).Build()
		if err := prepareNamespaces(ctx, kube, []string{target}); err != nil {
			t.Fatal(err)
		}
		var first corev1.Namespace
		if err := kube.Get(ctx, key, &first); err != nil {
			t.Fatalf("missing namespace was not prepared: %v", err)
		}
		if len(first.OwnerReferences) != 0 {
			t.Fatal("created namespace must not depend on an Application or another resource")
		}
		if err := prepareNamespaces(ctx, kube, []string{target}); err != nil {
			t.Fatal(err)
		}
		var after corev1.Namespace
		if err := kube.Get(ctx, key, &after); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(&first, &after) {
			t.Error("repeated bootstrap changed the namespace")
		}
		if creates != 1 || writes != 0 {
			t.Errorf("creates=%d updates/patches/deletes=%d; want 1 and 0", creates, writes)
		}
	})
	t.Run("existing foreign metadata and ownership unchanged", func(t *testing.T) {
		kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(foreign()).Build()
		var before corev1.Namespace
		if err := kube.Get(ctx, key, &before); err != nil {
			t.Fatal(err)
		}
		if err := prepareNamespaces(ctx, kube, []string{target}); err != nil {
			t.Fatal(err)
		}
		var after corev1.Namespace
		if err := kube.Get(ctx, key, &after); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(&before, &after) {
			t.Error("bootstrap changed existing namespace metadata, ownership or state")
		}
	})
	for _, tc := range []struct {
		name            string
		makeTerminating func(*corev1.Namespace)
	}{
		{"terminating phase", func(ns *corev1.Namespace) { ns.Status.Phase = corev1.NamespaceTerminating }},
		{"deletion timestamp", func(ns *corev1.Namespace) {
			stamp := metav1.NewTime(time.Unix(1000, 0))
			ns.DeletionTimestamp = &stamp
			ns.Finalizers = []string{"example.test/hold"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ns := foreign()
			tc.makeTerminating(ns)
			kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ns).Build()
			var before corev1.Namespace
			if err := kube.Get(ctx, key, &before); err != nil {
				t.Fatal(err)
			}
			if err := prepareNamespaces(ctx, kube, []string{target}); err == nil {
				t.Error("terminating namespace reported as prepared")
			}
			var after corev1.Namespace
			if err := kube.Get(ctx, key, &after); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(&before, &after) {
				t.Error("bootstrap changed terminating namespace")
			}
		})
	}
	t.Run("Get forbidden preserved", func(t *testing.T) {
		creates := 0
		kube := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, target, errors.New("synthetic denial"))
			},
			Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
				creates++
				return nil
			},
		}).Build()
		err := prepareNamespaces(ctx, kube, []string{target})
		if !apierrors.IsForbidden(err) {
			t.Errorf("Get failure classification lost: %v", err)
		}
		if creates != 0 {
			t.Error("attempted namespace create after unreadable existing state")
		}
	})
	t.Run("Create forbidden preserved", func(t *testing.T) {
		kube := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
			Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, target, errors.New("synthetic denial"))
			},
		}).Build()
		err := prepareNamespaces(ctx, kube, []string{target})
		if !apierrors.IsForbidden(err) {
			t.Errorf("Create failure classification lost: %v", err)
		}
		var namespace corev1.Namespace
		if err := kube.Get(ctx, key, &namespace); !apierrors.IsNotFound(err) {
			t.Error("denied namespace create left an object")
		}
	})
	for _, tc := range []struct {
		name        string
		terminating bool
	}{
		{"AlreadyExists race active namespace reread without adoption", false},
		{"AlreadyExists race terminating namespace rejected", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raced := false
			rereads := 0
			ns := foreign()
			if tc.terminating {
				ns.Status.Phase = corev1.NamespaceTerminating
			}
			var racedSnapshot corev1.Namespace
			kube := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if raced {
						rereads++
					}
					return c.Get(ctx, key, obj, opts...)
				},
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					if err := c.Create(ctx, ns); err != nil {
						return err
					}
					if err := c.Get(ctx, key, &racedSnapshot); err != nil {
						return err
					}
					raced = true
					return apierrors.NewAlreadyExists(schema.GroupResource{Resource: "namespaces"}, target)
				},
			}).Build()
			err := prepareNamespaces(ctx, kube, []string{target})
			if tc.terminating && err == nil {
				t.Error("race accepted terminating namespace")
			}
			if !tc.terminating && err != nil {
				t.Errorf("active existing namespace race failed: %v", err)
			}
			if !raced || rereads < 1 {
				t.Errorf("AlreadyExists did not trigger an existing namespace reread: raced=%v rereads=%d", raced, rereads)
			}
			var after corev1.Namespace
			if err := kube.Get(ctx, key, &after); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(&racedSnapshot, &after) {
				t.Error("bootstrap adopted or changed namespace created by another actor")
			}
		})
	}
	t.Run("AlreadyExists reread failure propagated", func(t *testing.T) {
		raced := false
		failure := errors.New("synthetic reread unavailable")
		kube := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if raced {
					return failure
				}
				return c.Get(ctx, key, obj, opts...)
			},
			Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
				raced = true
				return apierrors.NewAlreadyExists(schema.GroupResource{Resource: "namespaces"}, target)
			},
		}).Build()
		err := prepareNamespaces(ctx, kube, []string{target})
		if !errors.Is(err, failure) {
			t.Errorf("reread failure was not propagated: %v", err)
		}
	})
}
