//go:build integration

package operator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

var scopedManagerTestSequence atomic.Uint64

// TestRunAScopedManagerWithAdmissionAndDeploymentReconciliation verifies actual
// registration, scope and shutdown against an isolated API. It does not execute
// Pods or assess runtime ServiceAccount permissions.
func TestRunAScopedManagerWithAdmissionAndDeploymentReconciliation(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	environment := &envtest.Environment{
		CRDDirectoryPaths: []string{filepath.Join("..", "..", "config", "crd", "bases")}, ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{filepath.Join("..", "..", "config", "webhook")}},
	}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal("isolated Manager API server setup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated Manager API server shutdown failed")
		}
	})
	cfg.Timeout = 15 * time.Second
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("isolated Manager admin client setup failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	namespaces := []string{"manager-alpha", "manager-beta"}
	const outside = "manager-outside"
	for _, name := range append(append([]string(nil), namespaces...), outside) {
		if err := admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}); err != nil {
			t.Fatalf("synthetic namespace Create failed (%T)", err)
		}
	}
	serving := environment.WebhookInstallOptions
	config := Config{Namespaces: namespaces, IngressClassName: "test-class", CertDir: serving.LocalServingCertDir, WebhookPort: serving.LocalServingPort, HealthAddress: "0", ControllerName: fmt.Sprintf("scoped-fixture-%d", scopedManagerTestSequence.Add(1))}
	for _, scope := range [][]string{nil, {}, {""}} {
		invalid := config
		invalid.Namespaces = scope
		if _, err := NewManager(cfg, invalid); err == nil {
			t.Error("Manager accepted missing/empty namespace scope")
		}
	}
	manager, err := NewManager(cfg, config)
	if err != nil {
		t.Fatalf("configured Manager construction failed (%T)", err)
	}
	if manager == nil {
		t.Fatal("configured Manager constructor returned no Manager")
	}
	for _, kind := range []schema.GroupVersionKind{
		paasv1alpha1.GroupVersion.WithKind("Application"), corev1.SchemeGroupVersion.WithKind("Namespace"),
		appsv1.SchemeGroupVersion.WithKind("Deployment"), networkingv1.SchemeGroupVersion.WithKind("Ingress"),
	} {
		if _, err := manager.GetScheme().New(kind); err != nil {
			t.Errorf("Manager scheme lacks required kind %s", kind.Kind)
		}
	}
	managerDone := make(chan error, 1)
	stopped := false
	go func() { managerDone <- manager.Start(ctx) }()
	t.Cleanup(func() {
		if stopped {
			return
		}
		cancel()
		select {
		case err := <-managerDone:
			if err != nil {
				t.Error("Manager shutdown returned an error")
			}
		case <-time.After(10 * time.Second):
			t.Error("Manager did not stop after cancellation")
		}
	})
	ready := manager.GetWebhookServer().StartedChecker()
	deadline := time.Now().Add(15 * time.Second)
	for ready(nil) != nil {
		select {
		case <-managerDone:
			stopped = true
			t.Fatal("Manager exited before webhook readiness")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("Manager did not start its production TLS admission endpoint")
		}
		time.Sleep(50 * time.Millisecond)
	}
	apps := make(map[string]*paasv1alpha1.Application)
	for _, namespace := range append(append([]string(nil), namespaces...), outside) {
		app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Name: "same-name", Namespace: namespace}, Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		}}
		if err := admin.Create(ctx, app); err != nil {
			t.Fatalf("valid Application through production admission failed (%T)", err)
		}
		apps[namespace] = app
	}
	deployments := make(map[string]*appsv1.Deployment)
	deadline = time.Now().Add(15 * time.Second)
	for len(deployments) != len(namespaces) {
		select {
		case <-managerDone:
			stopped = true
			t.Fatal("Manager exited before reconciling configured namespaces")
		default:
		}
		for _, namespace := range namespaces {
			var list appsv1.DeploymentList
			if err := admin.List(ctx, &list, client.InNamespace(namespace)); err != nil {
				t.Fatalf("scoped Deployment list failed (%T)", err)
			}
			if len(list.Items) > 1 {
				t.Fatal("same Application produced duplicate Deployments")
			}
			if len(list.Items) == 1 {
				deployment := list.Items[0].DeepCopy()
				owner := metav1.GetControllerOf(deployment)
				if owner == nil || owner.UID != apps[namespace].UID || owner.Name != "same-name" || owner.Kind != "Application" {
					t.Fatal("Deployment controller ownership does not match the Application in its namespace")
				}
				deployments[namespace] = deployment
			}
		}
		if len(deployments) == len(namespaces) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("registered Manager did not reconcile both configured namespaces")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if apps[namespaces[0]].UID == apps[namespaces[1]].UID {
		t.Fatal("same-name cross-namespace fixture did not receive independent UIDs")
	}
	var outsideDeployments appsv1.DeploymentList
	if err := admin.List(ctx, &outsideDeployments, client.InNamespace(outside)); err != nil {
		t.Fatalf("outside Deployment list failed (%T)", err)
	}
	if len(outsideDeployments.Items) != 0 {
		t.Error("out-of-scope Application was reconciled")
	}
	var outsideApp paasv1alpha1.Application
	scopeContext, scopeCancel := context.WithTimeout(ctx, 5*time.Second)
	err = manager.GetCache().Get(scopeContext, client.ObjectKey{Namespace: outside, Name: "same-name"}, &outsideApp)
	scopeCancel()
	if err == nil || apierrors.IsNotFound(err) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Error("Manager cache did not reject the existing out-of-scope namespace")
	}

	before := apps[namespaces[0]].DeepCopy()
	if err := admin.Get(ctx, client.ObjectKeyFromObject(before), before); err != nil {
		t.Fatalf("valid Application Get failed (%T)", err)
	}
	invalid := before.DeepCopy()
	invalid.Spec.Image = "invalid image"
	err = admin.Update(ctx, invalid)
	if !apierrors.IsForbidden(err) && !apierrors.IsInvalid(err) && !apierrors.IsBadRequest(err) {
		t.Errorf("invalid Spec was not denied by production admission (%T)", err)
	}
	var after paasv1alpha1.Application
	if err := admin.Get(ctx, client.ObjectKeyFromObject(before), &after); err != nil {
		t.Fatalf("stored Application Get failed (%T)", err)
	}
	if before.Generation != after.Generation || !reflect.DeepEqual(before.Spec, after.Spec) {
		t.Error("invalid update changed stored Spec or generation")
	}
	var deployed appsv1.Deployment
	previous := deployments[namespaces[0]]
	if err := admin.Get(ctx, client.ObjectKeyFromObject(previous), &deployed); err != nil {
		t.Fatalf("previous Deployment Get failed (%T)", err)
	}
	if !reflect.DeepEqual(previous.Spec.Template, deployed.Spec.Template) {
		t.Error("invalid update changed the previous execution template")
	}
	cancel()
	select {
	case err := <-managerDone:
		stopped = true
		if err != nil {
			t.Error("Manager graceful shutdown returned an error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Manager did not shut down gracefully")
	}
}
