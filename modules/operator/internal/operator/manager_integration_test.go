//go:build integration

package operator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
	"k8s.io/client-go/rest"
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
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("isolated health port reservation failed")
	}
	config.HealthAddress = listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal("isolated health port release failed")
	}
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
	if err := manager.GetWebhookServer().StartedChecker()(nil); err == nil {
		t.Error("admission readiness reported success before serving started")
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
	t.Run("real readyz reports admission serving readiness", func(t *testing.T) {
		health := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
		defer health.CloseIdleConnections()
		deadline := time.Now().Add(10 * time.Second)
		for {
			response, err := health.Get("http://" + config.HealthAddress + "/readyz")
			if err == nil {
				response.Body.Close()
				if response.StatusCode == http.StatusOK {
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatal("actual /readyz did not report the serving admission endpoint ready")
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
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
	t.Run("unsupported base fields cannot select a same-name local source or damage previous resources", func(t *testing.T) {
		key := client.ObjectKeyFromObject(before)
		for _, object := range []client.Object{
			&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "local-reference-trap", Namespace: key.Namespace}, Data: map[string]string{"BASE": "local"}},
			&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "local-reference-trap", Namespace: key.Namespace}, Data: map[string][]byte{"BASE": []byte("synthetic-local")}},
		} {
			if err := admin.Create(ctx, object); err != nil {
				t.Fatal("local-reference trap setup failed")
			}
		}
		var valid paasv1alpha1.Application
		if err := admin.Get(ctx, key, &valid); err != nil {
			t.Fatal(err)
		}
		valid.Spec.BaseEnv = &paasv1alpha1.BaseEnvSource{Kind: "ConfigMap", Name: "local-reference-trap"}
		if err := json.Unmarshal([]byte(`[{"name":"PUBLIC","value":"public-before"},{"name":"TOKEN","value":"synthetic-secret-before","secret":true}]`), &valid.Spec.Env); err != nil {
			t.Fatal(err)
		}
		if err := admin.Update(ctx, &valid); err != nil {
			t.Fatal("valid base/env update failed")
		}
		var baselineDeployment appsv1.Deployment
		deadline := time.Now().Add(15 * time.Second)
		for {
			if err := admin.Get(ctx, client.ObjectKeyFromObject(previous), &baselineDeployment); err != nil {
				t.Fatal(err)
			}
			container := baselineDeployment.Spec.Template.Spec.Containers[0]
			if len(container.Env) == 2 && len(container.EnvFrom) == 1 && container.EnvFrom[0].ConfigMapRef != nil && container.EnvFrom[0].ConfigMapRef.Name == "local-reference-trap" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("valid update did not converge prior environment resources")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err := admin.Get(ctx, key, &valid); err != nil {
			t.Fatal(err)
		}
		var configMaps corev1.ConfigMapList
		var secrets corev1.SecretList
		if admin.List(ctx, &configMaps, client.InNamespace(key.Namespace)) != nil || admin.List(ctx, &secrets, client.InNamespace(key.Namespace)) != nil {
			t.Fatal("prior environment snapshots unavailable")
		}
		rawClient, err := rest.HTTPClientFor(cfg)
		if err != nil {
			t.Fatal("raw reference-update client setup failed")
		}
		for _, unsupported := range []string{`"namespace":"another"`, `"namespace":"` + key.Namespace + `"`, `"namespace":""`, `"namespace":null`, `"namespaceRef":{"name":"another"}`} {
			raw, err := json.Marshal(&valid)
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			var spec map[string]json.RawMessage
			if err := json.Unmarshal(object["spec"], &spec); err != nil {
				t.Fatal(err)
			}
			spec["baseEnv"] = json.RawMessage(`{"kind":"ConfigMap","name":"local-reference-trap",` + unsupported + `}`)
			object["spec"], err = json.Marshal(spec)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			request, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(cfg.Host, "/")+"/apis/paas.mhmirzaei.ir/v1alpha1/namespaces/"+key.Namespace+"/applications/"+key.Name, bytes.NewReader(body))
			if err != nil {
				t.Fatal("raw reference-update request setup failed")
			}
			request.Header.Set("Content-Type", "application/json")
			response, err := rawClient.Do(request)
			if err != nil {
				t.Fatal("raw reference-update request failed")
			}
			response.Body.Close()
			if response.StatusCode != http.StatusBadRequest && response.StatusCode != http.StatusForbidden && response.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("unsupported reference Update HTTP %d; want validation rejection", response.StatusCode)
			}
			var actual paasv1alpha1.Application
			var actualDeployment appsv1.Deployment
			if admin.Get(ctx, key, &actual) != nil || admin.Get(ctx, client.ObjectKeyFromObject(previous), &actualDeployment) != nil {
				t.Fatal("previous valid execution unavailable after rejected reference")
			}
			if actual.Generation != valid.Generation || !reflect.DeepEqual(actual.Spec, valid.Spec) || !reflect.DeepEqual(actualDeployment.Spec, baselineDeployment.Spec) {
				t.Error("rejected reference changed the previous Spec/generation/Deployment")
			}
			for i := range configMaps.Items {
				var actual corev1.ConfigMap
				prior := &configMaps.Items[i]
				if admin.Get(ctx, client.ObjectKeyFromObject(prior), &actual) != nil || !reflect.DeepEqual(prior, &actual) {
					t.Error("rejected reference changed a previous ConfigMap")
				}
			}
			for i := range secrets.Items {
				var actual corev1.Secret
				prior := &secrets.Items[i]
				if admin.Get(ctx, client.ObjectKeyFromObject(prior), &actual) != nil || !reflect.DeepEqual(prior, &actual) {
					t.Error("rejected reference changed a previous Secret")
				}
			}
		}
	})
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
