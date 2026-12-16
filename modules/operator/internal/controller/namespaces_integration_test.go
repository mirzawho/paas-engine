//go:build integration

package controller

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// TestBootstrapNamespacesThroughTheKubernetesAPI verifies the same bootstrap
// contract as the unit tests using an isolated API server. It does not evaluate
// Manager watch scope or the eventual Operator ServiceAccount's permissions.
func TestBootstrapNamespacesThroughTheKubernetesAPI(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	environment := &envtest.Environment{}
	config, err := environment.Start()
	if err != nil {
		t.Fatal("isolated namespace test API server startup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated namespace test API server shutdown failed")
		}
	})
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kube, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("isolated namespace test client setup failed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("missing namespace created without an owner", func(t *testing.T) {
		const name = "bootstrap-created"
		if err := prepareNamespaces(ctx, kube, []string{name}); err != nil {
			t.Fatalf("bootstrap failed (%T)", err)
		}
		var created corev1.Namespace
		if err := kube.Get(ctx, client.ObjectKey{Name: name}, &created); err != nil {
			t.Fatalf("created namespace Get failed (%T)", err)
		}
		if len(created.OwnerReferences) != 0 {
			t.Fatal("created namespace depends on an Application or another resource")
		}
		if created.UID == "" {
			t.Error("API server did not assign a namespace UID")
		}
		before := created.DeepCopy()
		if err := prepareNamespaces(ctx, kube, []string{name}); err != nil {
			t.Fatalf("repeated bootstrap failed (%T)", err)
		}
		var after corev1.Namespace
		if err := kube.Get(ctx, client.ObjectKey{Name: name}, &after); err != nil {
			t.Fatalf("repeated namespace Get failed (%T)", err)
		}
		if !reflect.DeepEqual(before, &after) {
			t.Error("repeat preparation changed the namespace or its resourceVersion")
		}
	})
	t.Run("existing namespace metadata and resourceVersion preserved", func(t *testing.T) {
		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "bootstrap-existing", Labels: map[string]string{"example.test/team": "independent"},
			Annotations:     map[string]string{"example.test/note": "preserve"},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "example.test/v1", Kind: "Team", Name: "independent", UID: "team-synthetic-uid"}},
		}}
		if err := kube.Create(ctx, namespace); err != nil {
			t.Fatalf("existing namespace fixture Create failed (%T)", err)
		}
		var before corev1.Namespace
		key := client.ObjectKey{Name: namespace.Name}
		if err := kube.Get(ctx, key, &before); err != nil {
			t.Fatalf("existing namespace Get failed (%T)", err)
		}
		for repetition := 0; repetition < 2; repetition++ {
			if err := prepareNamespaces(ctx, kube, []string{namespace.Name}); err != nil {
				t.Fatalf("existing namespace bootstrap failed (%T)", err)
			}
		}
		var after corev1.Namespace
		if err := kube.Get(ctx, key, &after); err != nil {
			t.Fatalf("existing namespace Get failed (%T)", err)
		}
		if !reflect.DeepEqual(&before, &after) {
			t.Error("existing namespace metadata, ownership, state or resourceVersion changed")
		}
	})
	t.Run("terminating namespace is rejected and preserved", func(t *testing.T) {
		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "bootstrap-terminating", Finalizers: []string{"example.test/hold"},
		}}
		if err := kube.Create(ctx, namespace); err != nil {
			t.Fatalf("terminating namespace fixture Create failed (%T)", err)
		}
		if err := kube.Delete(ctx, namespace); err != nil {
			t.Fatalf("terminating namespace fixture Delete failed (%T)", err)
		}
		key := client.ObjectKey{Name: namespace.Name}
		var before corev1.Namespace
		if err := kube.Get(ctx, key, &before); err != nil {
			t.Fatalf("terminating namespace Get failed (%T)", err)
		}
		if before.DeletionTimestamp == nil {
			t.Fatal("fixture did not enter deletion")
		}
		if err := prepareNamespaces(ctx, kube, []string{namespace.Name}); err == nil {
			t.Error("terminating namespace was accepted as ready")
		}
		var after corev1.Namespace
		if err := kube.Get(ctx, key, &after); err != nil {
			t.Fatalf("terminating namespace Get failed (%T)", err)
		}
		if !reflect.DeepEqual(&before, &after) {
			t.Error("bootstrap changed the terminating namespace")
		}
	})
}
