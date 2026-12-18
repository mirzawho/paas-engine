//go:build integration

package operator

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// TestDiscoverApplicationsInNamespacesCreatedAfterManagerReadiness describes: Discover Applications in namespaces created after Manager readiness
//
// Issue #34 AC-1, AC-3, AC-5 and AC-6: integration-tagged isolated API test starts the production Manager with explicit all-namespace scope after creating the first namespace; only after Manager readiness creates a second namespace. Same-name Applications in both namespaces produce independently owned same-namespace resources, and a source event/update in the second namespace is observed without restarting the Manager. Empty namespaces remain unchanged. This is API/watch coverage, not real workload or packaged ServiceAccount acceptance; retain the existing restricted-scope regression.
func TestDiscoverApplicationsInNamespacesCreatedAfterManagerReadiness(t *testing.T) {
	for _, mode := range []string{"http", "traefik-https"} {
		t.Run(mode, func(t *testing.T) { discoverScopeNetworkMode(t, mode) })
	}
}

func discoverScopeNetworkMode(t *testing.T, mode string) {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	useExistingCluster := false
	environment := &envtest.Environment{
		UseExistingCluster: &useExistingCluster,
		CRDDirectoryPaths:  []string{filepath.Join("..", "..", "config", "crd", "bases")}, ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{filepath.Join("..", "..", "config", "webhook")}},
	}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal("isolated cluster-scope API server setup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated cluster-scope API server shutdown failed")
		}
	})
	cfg.Timeout = 15 * time.Second
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme, apiextensionsv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("isolated cluster-scope client setup failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := installTestMiddlewareCRD(ctx, admin); err != nil {
		t.Fatal("isolated Middleware CRD installation failed")
	}
	if mode == "traefik-https" {
		if err := admin.Create(ctx, &networkingv1.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: "test-class"},
			Spec: networkingv1.IngressClassSpec{Controller: "traefik.io/ingress-controller"}}); err != nil {
			t.Fatal("isolated selected IngressClass installation failed")
		}
	}
	const before = "operator-scope-before"
	const after = "operator-scope-after"
	const empty = "operator-scope-empty"
	for _, namespace := range []string{before, empty} {
		if err := admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: namespace, Labels: map[string]string{"example.test/preserve": "true"},
			Annotations: map[string]string{"example.test/note": "synthetic"},
		}}); err != nil {
			t.Fatalf("test namespace Create failed (%T); do not adopt existing fixtures", err)
		}
	}
	var absent corev1.Namespace
	if err := admin.Get(ctx, client.ObjectKey{Name: after}, &absent); !apierrors.IsNotFound(err) {
		t.Fatal("post-readiness namespace must not exist during setup")
	}
	unrelated := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "unrelated", Namespace: empty}, Data: map[string]string{"PRESERVE": "synthetic"}}
	if err := admin.Create(ctx, unrelated); err != nil {
		t.Fatal("unrelated fixture Create failed")
	}
	var emptyBefore corev1.Namespace
	if err := admin.Get(ctx, client.ObjectKey{Name: empty}, &emptyBefore); err != nil {
		t.Fatal("empty namespace snapshot failed")
	}
	serving := environment.WebhookInstallOptions
	baseConfig := Config{IngressClassName: "test-class", NetworkMode: mode, CertDir: serving.LocalServingCertDir, WebhookPort: serving.LocalServingPort, HealthAddress: "0"}
	t.Run("programmatic missing and invalid restricted scope", func(t *testing.T) {
		for _, scope := range [][]string{nil, {}, {""}, {"alpha", ""}, {"synthetic-scope-marker/invalid"}} {
			config := baseConfig
			config.Namespaces = scope
			if _, err := NewManager(cfg, config); err == nil {
				t.Error("programmatic Manager accepted missing or invalid restricted scope")
			}
		}
	})
	t.Run("programmatic all scope rejects any restricted list", func(t *testing.T) {
		for _, scope := range [][]string{{}, {before}, {""}, {"synthetic-scope-marker/invalid"}} {
			config := baseConfig
			setAllNamespacesSetting(t, &config, true)
			config.Namespaces = scope
			if _, err := NewManager(cfg, config); err == nil {
				t.Error("programmatic Manager accepted simultaneous all and restricted scope")
			}
		}
	})
	// Exercise the programmatic Manager contract independently of flag parsing.
	// Adding only the missing field lets this path measure runtime behavior.
	config := baseConfig
	setAllNamespacesSetting(t, &config, true)
	config.ControllerName = fmt.Sprintf("cluster-scope-fixture-%d", scopedManagerTestSequence.Add(1))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("health port reservation failed")
	}
	config.HealthAddress = listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal("health port release failed")
	}
	operator, err := NewManager(cfg, config)
	if err != nil {
		t.Fatalf("explicit all-namespace Manager construction failed (%T)", err)
	}
	done := make(chan error, 1)
	stopped := false
	go func() { done <- operator.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		if stopped {
			return
		}
		select {
		case err := <-done:
			if err != nil {
				t.Error("cluster-scope Manager shutdown failed")
			}
		case <-time.After(10 * time.Second):
			t.Error("cluster-scope Manager did not stop")
		}
	})
	wait := func(label string, condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			select {
			case <-done:
				stopped = true
				t.Fatalf("Manager exited while waiting for %s", label)
			default:
			}
			if condition() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", label)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	health := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	defer health.CloseIdleConnections()
	wait("production Manager readiness", func() bool {
		response, err := health.Get("http://" + config.HealthAddress + "/readyz")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	})
	syncCtx, syncCancel := context.WithTimeout(ctx, 15*time.Second)
	synced := operator.GetCache().WaitForCacheSync(syncCtx)
	syncCancel()
	if !synced {
		t.Fatal("Manager cache did not sync before second namespace creation")
	}
	if err := admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: after}}); err != nil {
		t.Fatalf("post-readiness namespace Create failed (%T); do not adopt existing fixtures", err)
	}
	apps := make(map[string]*paasv1alpha1.Application)
	bases := make(map[string]*corev1.ConfigMap)
	for _, namespace := range []string{before, after} {
		base := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "same-base", Namespace: namespace}, Data: map[string]string{"MODE": namespace}}
		if err := admin.Create(ctx, base); err != nil {
			t.Fatal("same-namespace environment fixture Create failed")
		}
		bases[namespace] = base.DeepCopy()
		app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Name: "scope-nginx", Namespace: namespace}, Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
			BaseEnv: &paasv1alpha1.BaseEnvSource{Kind: "ConfigMap", Name: base.Name},
		}}
		if mode == "traefik-https" {
			port := int32(80)
			domain := namespace + ".example.test"
			app.Spec.Port, app.Spec.Domain = &port, &domain
		}
		if err := admin.Create(ctx, app); err != nil {
			t.Fatalf("Application Create through admission failed (%T)", err)
		}
		apps[namespace] = app
	}
	deploymentFor := func(namespace string) *appsv1.Deployment {
		var deployments appsv1.DeploymentList
		if err := admin.List(ctx, &deployments, client.InNamespace(namespace)); err != nil {
			t.Fatal("Deployment List failed")
		}
		if len(deployments.Items) > 1 {
			t.Fatal("same Application produced duplicate Deployments")
		}
		if len(deployments.Items) == 0 {
			return nil
		}
		deployment := deployments.Items[0].DeepCopy()
		owner := metav1.GetControllerOf(deployment)
		app := apps[namespace]
		if deployment.Namespace != namespace || owner == nil || owner.UID != app.UID || owner.Name != app.Name || owner.Kind != "Application" || owner.APIVersion != paasv1alpha1.GroupVersion.String() {
			t.Fatal("Deployment is not independently owned by its same-namespace Application")
		}
		return deployment
	}
	deployments := make(map[string]*appsv1.Deployment)
	wait("same-name Applications in old and newly created namespaces", func() bool {
		for _, namespace := range []string{before, after} {
			deployment := deploymentFor(namespace)
			if deployment == nil || len(deployment.Spec.Template.Spec.Containers) != 1 {
				return false
			}
			container := deployment.Spec.Template.Spec.Containers[0]
			from := container.EnvFrom
			if len(from) != 1 || from[0].ConfigMapRef == nil || from[0].ConfigMapRef.Name != bases[namespace].Name || from[0].SecretRef != nil {
				return false
			}
			if deployment.Spec.Template.Annotations["paas.mhmirzaei.ir/base-version"] != bases[namespace].ResourceVersion ||
				container.Resources.Requests.Memory().String() != "128Mi" {
				return false
			}
			deployments[namespace] = deployment
		}
		return true
	})
	if apps[before].UID == apps[after].UID || deployments[before].UID == deployments[after].UID {
		t.Fatal("same-name fixtures lack independently assigned UIDs")
	}
	if mode == "traefik-https" {
		for _, namespace := range []string{before, after} {
			app := apps[namespace]
			waitForIdentityRouting(t, ctx, admin, app, deployments[namespace].Name, 80, *app.Spec.Domain, "web", "websecure", "letsencrypt")
		}
	}
	// Update only the external source. No direct Reconcile call, restart, or
	// Application change may hide a missing new-namespace source watch.
	changedBase := bases[after].DeepCopy()
	changedBase.Data["MODE"] = "synthetic-updated"
	if err := admin.Update(ctx, changedBase); err != nil {
		t.Fatal("post-readiness source Update failed")
	}
	if changedBase.ResourceVersion == bases[after].ResourceVersion {
		t.Fatal("source Update did not receive a new resource version")
	}
	wait("new-namespace source event reflected in Deployment", func() bool {
		deployment := deploymentFor(after)
		return deployment != nil && deployment.Spec.Template.Annotations["paas.mhmirzaei.ir/base-version"] == changedBase.ResourceVersion
	})
	currentBefore := deploymentFor(before)
	if currentBefore == nil || !reflect.DeepEqual(currentBefore.Spec, deployments[before].Spec) {
		t.Error("same-name source update crossed namespace boundaries")
	}
	var unchangedApp paasv1alpha1.Application
	if err := admin.Get(ctx, client.ObjectKeyFromObject(apps[after]), &unchangedApp); err != nil {
		t.Fatal("post-source-event Application Get failed")
	}
	if unchangedApp.Generation != apps[after].Generation || !reflect.DeepEqual(unchangedApp.Spec, apps[after].Spec) {
		t.Error("source event changed Application configuration")
	}
	afterDeployment := deploymentFor(after)
	var changedApp paasv1alpha1.Application
	if err := admin.Get(ctx, client.ObjectKeyFromObject(apps[before]), &changedApp); err != nil {
		t.Fatal("pre-existing Application Get failed")
	}
	changedApp.Spec.Resources.Memory = "192Mi"
	if err := admin.Update(ctx, &changedApp); err != nil {
		t.Fatal("pre-existing Application Update failed")
	}
	wait("pre-existing Application memory update", func() bool {
		deployment := deploymentFor(before)
		return deployment != nil && len(deployment.Spec.Template.Spec.Containers) == 1 &&
			deployment.Spec.Template.Spec.Containers[0].Resources.Requests.Memory().String() == "192Mi"
	})
	if actual := deploymentFor(after); actual == nil || afterDeployment == nil || !reflect.DeepEqual(actual.Spec, afterDeployment.Spec) {
		t.Error("first Application update changed second Application's Deployment")
	}
	for _, expected := range []*corev1.ConfigMap{bases[before], changedBase, unrelated} {
		var actual corev1.ConfigMap
		if err := admin.Get(ctx, client.ObjectKeyFromObject(expected), &actual); err != nil || !reflect.DeepEqual(&actual, expected) {
			t.Error("reconciliation changed an external or unrelated source")
		}
	}
	var emptyAfter corev1.Namespace
	if err := admin.Get(ctx, client.ObjectKey{Name: empty}, &emptyAfter); err != nil || !reflect.DeepEqual(emptyBefore, emptyAfter) {
		t.Error("all-namespace reconciliation adopted, relabeled, or changed an empty namespace")
	}
	var emptyConfigMaps corev1.ConfigMapList
	if err := admin.List(ctx, &emptyConfigMaps, client.InNamespace(empty)); err != nil {
		t.Fatal("empty namespace ConfigMap List failed")
	}
	if len(emptyConfigMaps.Items) != 1 || emptyConfigMaps.Items[0].Name != unrelated.Name {
		t.Error("all-namespace mode created environment sources without an Application")
	}
	for _, list := range []client.ObjectList{&paasv1alpha1.ApplicationList{}, &appsv1.DeploymentList{}, &corev1.ServiceList{}, &networkingv1.IngressList{}, &corev1.SecretList{}} {
		if err := admin.List(ctx, list, client.InNamespace(empty)); err != nil {
			t.Fatal("empty namespace resource List failed")
		}
		objects, err := meta.ExtractList(list)
		if err != nil || len(objects) != 0 {
			t.Error("all-namespace mode created resources without an Application")
		}
	}
}
