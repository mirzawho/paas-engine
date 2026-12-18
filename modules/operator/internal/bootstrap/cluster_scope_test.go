package bootstrap

import (
	"context"
	"errors"
	"reflect"
	"testing"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// TestBootstrapAllNamespaceInstallationWithoutPreparingUserNamespaces describes: Bootstrap all namespace installation without preparing user namespaces
//
// Issue #34 AC-1 AC-3 AC-8: cluster-wide bootstrap invoked without a target namespace list prepares only system admission resources. Existing user namespace metadata and unrelated sources remain byte-for-byte unchanged; unrelated terminating namespaces do not impede bootstrap; bootstrap does not list discover create or relabel user namespaces. Existing restricted bootstrap behavior is retained. Use fake or isolated API evidence accurately and retain ownership and TLS conflict coverage.
func TestBootstrapAllNamespaceInstallationWithoutPreparingUserNamespaces(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := admissionv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	existing := []client.Object{
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "scope-before", Labels: map[string]string{"example.test/owner": "external"}, Annotations: map[string]string{"example.test/note": "preserve"}}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "scope-terminating", Labels: map[string]string{"example.test/owner": "external"}}, Status: corev1.NamespaceStatus{Phase: corev1.NamespaceTerminating}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "external-source", Namespace: "scope-before"}, Data: map[string]string{"value": "unchanged"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "external-source", Namespace: "scope-before"}, Data: map[string][]byte{"value": []byte("synthetic-unchanged")}},
	}
	store := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing...).Build()
	before := make([]client.Object, len(existing))
	for i, object := range existing {
		before[i] = object.DeepCopyObject().(client.Object)
		if err := store.Get(ctx, client.ObjectKeyFromObject(object), before[i]); err != nil {
			t.Fatal("could not snapshot synthetic source")
		}
	}
	forbidden, writes := 0, 0
	deny := func() error {
		forbidden++
		return errors.New("user namespace access is outside cluster-wide bootstrap")
	}
	permittedWrite := func(object client.Object) bool {
		switch object.(type) {
		case *corev1.Namespace:
			return object.GetName() == operatorNamespace
		case *corev1.Secret:
			return object.GetNamespace() == operatorNamespace && object.GetName() == tlsSecretName
		case *admissionv1.ValidatingWebhookConfiguration:
			return object.GetName() == webhookName
		default:
			return false
		}
	}
	kube := interceptor.NewClient(store, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, object client.Object, opts ...client.GetOption) error {
			if _, ok := object.(*corev1.Namespace); ok && key.Name != operatorNamespace {
				return deny()
			}
			return c.Get(ctx, key, object, opts...)
		},
		List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
			// Installation has named system inputs; it needs no discovery of
			// user namespaces or environment sources.
			return deny()
		},
		Create: func(ctx context.Context, c client.WithWatch, object client.Object, opts ...client.CreateOption) error {
			if !permittedWrite(object) {
				return deny()
			}
			writes++
			return c.Create(ctx, object, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, object client.Object, opts ...client.UpdateOption) error {
			if !permittedWrite(object) {
				return deny()
			}
			writes++
			return c.Update(ctx, object, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, object client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if !permittedWrite(object) {
				return deny()
			}
			writes++
			return c.Patch(ctx, object, patch, opts...)
		},
		Delete: func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error { return deny() },
		DeleteAllOf: func(context.Context, client.WithWatch, client.Object, ...client.DeleteAllOfOption) error {
			return deny()
		},
	})
	if err := Run(ctx, kube, nil); err != nil {
		t.Fatalf("cluster-wide bootstrap must ignore unrelated terminating namespaces: %v", err)
	}
	if forbidden != 0 {
		t.Error("bootstrap attempted namespace discovery or an unrelated resource operation")
	}
	var secret corev1.Secret
	var webhook admissionv1.ValidatingWebhookConfiguration
	if err := store.Get(ctx, client.ObjectKey{Namespace: operatorNamespace, Name: tlsSecretName}, &secret); err != nil {
		t.Fatal("bootstrap did not prepare the system TLS Secret")
	}
	if !validTLS(secret.Data) {
		t.Error("bootstrap did not create valid Service TLS material")
	}
	if err := store.Get(ctx, client.ObjectKey{Name: webhookName}, &webhook); err != nil {
		t.Fatal("bootstrap did not prepare system admission")
	}
	if !reflect.DeepEqual(webhook.Webhooks, desiredWebhook(secret.Data["ca.crt"]).Webhooks) {
		t.Error("admission trust or fail-closed namespaced Application rules differ")
	}
	writes = 0
	if err := Run(ctx, kube, nil); err != nil {
		t.Fatal("repeat cluster-wide bootstrap failed")
	}
	if writes != 0 || forbidden != 0 {
		t.Error("repeat cluster-wide bootstrap is not read-only and bounded")
	}
	for i, object := range existing {
		after := object.DeepCopyObject().(client.Object)
		if err := store.Get(ctx, client.ObjectKeyFromObject(object), after); err != nil || !reflect.DeepEqual(before[i], after) {
			t.Errorf("bootstrap changed external fixture %T", object)
		}
	}
	var namespaces corev1.NamespaceList
	if err := store.List(ctx, &namespaces); err != nil || len(namespaces.Items) != 3 {
		t.Error("bootstrap created user namespaces or removed existing namespaces")
	}
}
