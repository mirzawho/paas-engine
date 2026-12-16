//go:build integration

package operator

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	applicationadmission "github.com/mirzawho/paas-engine/modules/operator/internal/admission"
	applicationcontroller "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	ctrladmission "sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// TestConvergeNetworkLifecycleThroughKubernetesAPI covers the missing real-API
// lifecycle matrix from issues #11 and #12. Reconciliation is called directly
// with real clients; Manager event delivery is covered by the recovery tests.
// Envtest runs no Pods, GC or Ingress Controller: this proves neither packet
// routing, application HTTP reachability nor workload/rollout timing.
func TestConvergeNetworkLifecycleThroughKubernetesAPI(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	environment := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{filepath.Join("..", "..", "config", "webhook")}},
	}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal("isolated network lifecycle API server setup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated network lifecycle API server shutdown failed")
		}
	})
	cfg.Timeout = 15 * time.Second
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	kube, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("network lifecycle real client setup failed")
	}
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		t.Fatal("network lifecycle raw API client setup failed")
	}
	serving := environment.WebhookInstallOptions
	server := webhook.NewServer(webhook.Options{Host: serving.LocalServingHost, Port: serving.LocalServingPort, CertDir: serving.LocalServingCertDir})
	server.Register("/validate-application", &ctrladmission.Webhook{Handler: &applicationadmission.Handler{}})
	ctx, cancel := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-serverDone:
			if err != nil {
				t.Error("network lifecycle TLS admission shutdown failed")
			}
		case <-time.After(10 * time.Second):
			t.Error("network lifecycle TLS admission did not stop")
		}
	})
	ready := server.StartedChecker()
	deadline := time.Now().Add(10 * time.Second)
	for ready(nil) != nil {
		if time.Now().After(deadline) {
			t.Fatal("production TLS admission endpoint did not become ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	const ingressClass = "network-fixture-class"
	reconciler := &applicationcontroller.Reconciler{Client: kube, APIReader: kube, Scheme: scheme, IngressClassName: ingressClass}
	reconcile := func(t *testing.T, app *paasv1alpha1.Application) {
		t.Helper()
		if _, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)}); err != nil {
			t.Fatalf("production network reconciliation failed (%T)", err)
		}
	}
	encode := func(t *testing.T, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal("network fixture JSON encoding failed")
		}
		return raw
	}
	request := func(t *testing.T, method, path string, body []byte, wantStatus int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.Host, "/")+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal("network lifecycle API request construction failed")
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("network lifecycle API request failed (%T)", err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal("network lifecycle API response read failed")
		}
		if response.StatusCode != wantStatus {
			t.Fatalf("%s Application HTTP %d; want %d", method, response.StatusCode, wantStatus)
		}
		return raw
	}
	collection := func(namespace string) string {
		return "/apis/" + paasv1alpha1.GroupVersion.String() + "/namespaces/" + namespace + "/applications"
	}
	// nil omits domain; RawMessage("null") sends an explicit JSON null. Do not
	// round-trip these inputs through the typed Domain pointer with omitempty.
	spec := func(port int32, domain json.RawMessage) map[string]any {
		value := map[string]any{"image": "nginx:latest", "resources": map[string]string{"cpu": "100m", "memory": "128Mi"}}
		if port != 0 {
			value["port"] = port
		}
		if domain != nil {
			value["domain"] = domain
		}
		return value
	}
	decodeApp := func(t *testing.T, raw []byte) *paasv1alpha1.Application {
		t.Helper()
		var app paasv1alpha1.Application
		if err := json.Unmarshal(raw, &app); err != nil {
			t.Fatal("stored Application decoding failed")
		}
		if app.UID == "" || app.Generation == 0 {
			t.Fatal("Application lacks API-assigned UID/generation")
		}
		return &app
	}
	checkDomain := func(t *testing.T, app *paasv1alpha1.Application, domain json.RawMessage) {
		t.Helper()
		raw := request(t, http.MethodGet, collection(app.Namespace)+"/"+app.Name, nil, http.StatusOK)
		var stored struct {
			Spec map[string]json.RawMessage `json:"spec"`
		}
		if err := json.Unmarshal(raw, &stored); err != nil {
			t.Fatal("stored raw Spec decoding failed")
		}
		got, present := stored.Spec["domain"]
		if present != (domain != nil) || !bytes.Equal(got, domain) {
			t.Error("API did not retain the independently supplied domain representation")
		}
		if app.Spec.Port == nil {
			if _, present := stored.Spec["port"]; present {
				t.Error("API defaulted an absent port")
			}
		}
	}
	create := func(t *testing.T, namespace string, port int32, domain json.RawMessage) *paasv1alpha1.Application {
		t.Helper()
		if err := kube.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}); err != nil {
			t.Fatalf("network fixture namespace Create failed (%T)", err)
		}
		raw := request(t, http.MethodPost, collection(namespace), encode(t, map[string]any{
			"apiVersion": paasv1alpha1.GroupVersion.String(), "kind": "Application",
			"metadata": map[string]string{"name": "network-app", "namespace": namespace}, "spec": spec(port, domain),
		}), http.StatusCreated)
		app := decodeApp(t, raw)
		checkDomain(t, app, domain)
		return app
	}
	update := func(t *testing.T, app *paasv1alpha1.Application, port int32, domain json.RawMessage, wantStatus int) *paasv1alpha1.Application {
		t.Helper()
		path := collection(app.Namespace) + "/" + app.Name
		before := request(t, http.MethodGet, path, nil, http.StatusOK)
		previous := decodeApp(t, before)
		var object map[string]json.RawMessage
		if err := json.Unmarshal(before, &object); err != nil {
			t.Fatal("raw Application update decoding failed")
		}
		object["spec"] = encode(t, spec(port, domain))
		raw := request(t, http.MethodPut, path, encode(t, object), wantStatus)
		if wantStatus != http.StatusOK {
			var status metav1.Status
			if err := json.Unmarshal(raw, &status); err != nil || status.Reason != metav1.StatusReasonForbidden || !strings.Contains(status.Message, "spec.domain") {
				t.Fatal("port removal was not denied for the nonempty domain by production admission")
			}
			return previous
		}
		next := decodeApp(t, raw)
		if next.UID != previous.UID || next.Generation != previous.Generation+1 {
			t.Error("valid Spec change lost Application identity or failed to advance generation")
		}
		checkDomain(t, next, domain)
		return next
	}
	owned := func(t *testing.T, object client.Object, app *paasv1alpha1.Application) {
		t.Helper()
		owner := metav1.GetControllerOf(object)
		if object.GetUID() == "" || object.GetNamespace() != app.Namespace || owner == nil || owner.UID != app.UID || owner.Name != app.Name || owner.Kind != "Application" || owner.APIVersion != paasv1alpha1.GroupVersion.String() {
			t.Fatal("resource controller ownership does not identify this Application UID/namespace")
		}
	}
	type resources struct {
		deployment *appsv1.Deployment
		service    *corev1.Service
		ingress    *networkingv1.Ingress
	}
	snapshot := func(t *testing.T, app *paasv1alpha1.Application, services, ingresses int) resources {
		t.Helper()
		var deployments appsv1.DeploymentList
		var serviceList corev1.ServiceList
		var ingressList networkingv1.IngressList
		scope := client.InNamespace(app.Namespace)
		if kube.List(ctx, &deployments, scope) != nil || kube.List(ctx, &serviceList, scope) != nil || kube.List(ctx, &ingressList, scope) != nil {
			t.Fatal("network lifecycle resource List failed")
		}
		if len(deployments.Items) != 1 || len(serviceList.Items) != services || len(ingressList.Items) != ingresses {
			t.Fatalf("got Deployment/Service/Ingress counts %d/%d/%d; want 1/%d/%d", len(deployments.Items), len(serviceList.Items), len(ingressList.Items), services, ingresses)
		}
		result := resources{deployment: deployments.Items[0].DeepCopy()}
		owned(t, result.deployment, app)
		if services == 1 {
			result.service = serviceList.Items[0].DeepCopy()
			owned(t, result.service, app)
		}
		if ingresses == 1 {
			result.ingress = ingressList.Items[0].DeepCopy()
			owned(t, result.ingress, app)
		}
		return result
	}
	checkService := func(t *testing.T, current resources, port int32) {
		t.Helper()
		service, deployment := current.service, current.deployment
		if service.Spec.Type != corev1.ServiceTypeClusterIP || service.Spec.ClusterIP == "" || service.Spec.ClusterIP == corev1.ClusterIPNone || len(service.Spec.ClusterIPs) == 0 || service.Spec.ClusterIPs[0] != service.Spec.ClusterIP || len(service.Spec.Ports) != 1 {
			t.Fatal("expected a real API-allocated ClusterIP Service with one port")
		}
		p := service.Spec.Ports[0]
		if p.Port != port || p.Protocol != corev1.ProtocolTCP || p.TargetPort != intstr.FromInt32(port) {
			t.Error("Service does not map the explicit TCP port to the same targetPort")
		}
		if len(service.Spec.Selector) == 0 || !reflect.DeepEqual(service.Spec.Selector, deployment.Spec.Selector.MatchLabels) {
			t.Fatal("Service selector does not match this Application's Deployment identity")
		}
		for key, value := range service.Spec.Selector {
			if deployment.Spec.Template.Labels[key] != value {
				t.Error("Service selector does not match the owned Pod template")
			}
		}
		containers := deployment.Spec.Template.Spec.Containers
		if len(containers) != 1 || len(containers[0].Ports) != 1 || containers[0].Ports[0].ContainerPort != port || containers[0].Ports[0].Protocol != corev1.ProtocolTCP {
			t.Error("Deployment does not declare the explicit TCP container port")
		}
	}
	checkIngress := func(t *testing.T, current resources, domain string, port int32) {
		t.Helper()
		checkService(t, current, port)
		ingress := current.ingress
		if ingress.Spec.IngressClassName == nil || *ingress.Spec.IngressClassName != ingressClass || len(ingress.Spec.TLS) != 0 || ingress.Spec.DefaultBackend != nil || len(ingress.Spec.Rules) != 1 {
			t.Fatal("expected standard HTTP Ingress using the configured class and one rule")
		}
		rule := ingress.Spec.Rules[0]
		if rule.Host != domain || rule.HTTP == nil || len(rule.HTTP.Paths) != 1 {
			t.Fatal("Ingress Host/path does not match the accepted domain")
		}
		path := rule.HTTP.Paths[0]
		if path.Path != "/" || path.PathType == nil || *path.PathType != networkingv1.PathTypePrefix || path.Backend.Resource != nil || path.Backend.Service == nil || path.Backend.Service.Name != current.service.Name || path.Backend.Service.Port.Number != port || path.Backend.Service.Port.Name != "" {
			t.Error("Ingress root Prefix backend does not identify this Application's Service and port")
		}
	}
	checkUnchangedSpecs := func(t *testing.T, before, after resources) {
		t.Helper()
		if before.deployment.UID != after.deployment.UID || !reflect.DeepEqual(before.deployment.Spec, after.deployment.Spec) {
			t.Error("rejected port removal damaged the previous Deployment identity/specification")
		}
		if before.service.UID != after.service.UID || !reflect.DeepEqual(before.service.Spec, after.service.Spec) {
			t.Error("rejected port removal damaged the previous Service identity/specification")
		}
		if before.ingress.UID != after.ingress.UID || !reflect.DeepEqual(before.ingress.Spec, after.ingress.Spec) {
			t.Error("rejected port removal damaged the previous Ingress identity/specification")
		}
	}

	t.Run("add change reject remove and recreate", func(t *testing.T) {
		app := create(t, "network-lifecycle", 0, nil)
		reconcile(t, app)
		initial := snapshot(t, app, 0, 0)
		deploymentUID := initial.deployment.UID
		if len(initial.deployment.Spec.Template.Spec.Containers) != 1 || len(initial.deployment.Spec.Template.Spec.Containers[0].Ports) != 0 {
			t.Fatal("no-port Application inferred a container port")
		}
		app = update(t, app, 80, nil, http.StatusOK)
		reconcile(t, app)
		current := snapshot(t, app, 1, 0)
		checkService(t, current, 80)
		if current.deployment.UID != deploymentUID {
			t.Fatal("adding port replaced the Deployment")
		}

		fixture := current.service.DeepCopy()
		fixture.Labels = map[string]string{"observer.example.test/note": "preserve-label"}
		fixture.Annotations = map[string]string{"observer.example.test/note": "preserve-annotation"}
		if err := kube.Update(ctx, fixture); err != nil {
			t.Fatalf("unrelated Service metadata fixture update failed (%T)", err)
		}
		before := snapshot(t, app, 1, 0)
		app = update(t, app, 8080, nil, http.StatusOK)
		reconcile(t, app)
		current = snapshot(t, app, 1, 0)
		checkService(t, current, 8080)
		expected := before.service.Spec.DeepCopy()
		expected.Ports[0].Port = 8080
		expected.Ports[0].TargetPort = intstr.FromInt32(8080)
		if current.service.UID != before.service.UID || !reflect.DeepEqual(expected, &current.service.Spec) || !reflect.DeepEqual(before.service.Labels, current.service.Labels) || !reflect.DeepEqual(before.service.Annotations, current.service.Annotations) || !reflect.DeepEqual(before.service.OwnerReferences, current.service.OwnerReferences) {
			t.Error("port change lost Service identity, API allocations, unmanaged fields or unrelated metadata")
		}
		stable := current.service.DeepCopy()
		for range 3 {
			reconcile(t, app)
			current = snapshot(t, app, 1, 0)
			if stable.ResourceVersion != current.service.ResourceVersion || !reflect.DeepEqual(stable, current.service) {
				t.Error("stable reconciliation needlessly rewrote the real API Service")
			}
		}

		app = update(t, app, 8080, json.RawMessage(`"app.example.test"`), http.StatusOK)
		reconcile(t, app)
		current = snapshot(t, app, 1, 1)
		checkIngress(t, current, "app.example.test", 8080)
		ingressUID := current.ingress.UID
		app = update(t, app, 80, json.RawMessage(`"next.example.test"`), http.StatusOK)
		reconcile(t, app)
		current = snapshot(t, app, 1, 1)
		checkIngress(t, current, "next.example.test", 80)
		if current.ingress.UID != ingressUID || current.service.UID != stable.UID || current.deployment.UID != deploymentUID {
			t.Error("valid domain/port change replaced resource identities")
		}

		previous := update(t, app, 0, json.RawMessage(`"next.example.test"`), http.StatusForbidden)
		var stored paasv1alpha1.Application
		if err := kube.Get(ctx, client.ObjectKeyFromObject(app), &stored); err != nil {
			t.Fatal("Application Get after rejected update failed")
		}
		if stored.Generation != previous.Generation || !reflect.DeepEqual(stored.Spec, previous.Spec) {
			t.Error("rejected port removal changed stored Spec/generation")
		}
		checkUnchangedSpecs(t, current, snapshot(t, &stored, 1, 1))
		// Reconcile again as well as inspecting immediately: a rejected request
		// must not alter the last valid resource specifications on the next pass.
		before = current
		reconcile(t, &stored)
		current = snapshot(t, &stored, 1, 1)
		checkUnchangedSpecs(t, before, current)

		owned(t, current.service, &stored)
		deleted := current.service.DeepCopy()
		uid, version := deleted.UID, deleted.ResourceVersion
		if err := kube.Delete(ctx, deleted, client.Preconditions{UID: &uid, ResourceVersion: &version}); err != nil {
			t.Fatalf("required owned Service fixture Delete failed (%T)", err)
		}
		var absent corev1.Service
		if err := kube.Get(ctx, client.ObjectKeyFromObject(deleted), &absent); !apierrors.IsNotFound(err) {
			t.Fatal("required Service was not absent before reconciliation")
		}
		reconcile(t, &stored)
		current = snapshot(t, &stored, 1, 1)
		checkIngress(t, current, "next.example.test", 80)
		if current.service.UID == deleted.UID || current.service.Name != deleted.Name {
			t.Error("required Service was not recreated with a fresh UID at the same name")
		}
		if current.deployment.UID != deploymentUID || current.ingress.UID != ingressUID {
			t.Error("Service recreation replaced Deployment or Ingress")
		}
		var afterRecovery paasv1alpha1.Application
		if err := kube.Get(ctx, client.ObjectKeyFromObject(&stored), &afterRecovery); err != nil {
			t.Fatal("Application Get after Service recreation failed")
		}
		if afterRecovery.Generation != stored.Generation || !reflect.DeepEqual(afterRecovery.Spec, stored.Spec) {
			t.Error("Service recreation required or changed Application Spec")
		}
		app = update(t, &stored, 0, nil, http.StatusOK)
		reconcile(t, app)
		current = snapshot(t, app, 0, 0)
		if current.deployment.UID != deploymentUID || len(current.deployment.Spec.Template.Spec.Containers[0].Ports) != 0 {
			t.Error("simultaneous port/domain removal replaced Deployment or retained its port")
		}
	})

	for _, tc := range []struct {
		name   string
		domain json.RawMessage
	}{
		{"absent", nil},
		{"null", json.RawMessage(`null`)},
		{"empty", json.RawMessage(`""`)},
	} {
		t.Run("independent domain "+tc.name, func(t *testing.T) {
			// Each representation starts independently, covers both port states,
			// and removes an actual production-owned Ingress via a raw PUT.
			app := create(t, "network-domain-"+tc.name, 0, tc.domain)
			reconcile(t, app)
			initial := snapshot(t, app, 0, 0)
			app = update(t, app, 80, tc.domain, http.StatusOK)
			reconcile(t, app)
			current := snapshot(t, app, 1, 0)
			checkService(t, current, 80)
			app = update(t, app, 80, json.RawMessage(`"app.example.test"`), http.StatusOK)
			reconcile(t, app)
			withIngress := snapshot(t, app, 1, 1)
			checkIngress(t, withIngress, "app.example.test", 80)
			app = update(t, app, 80, tc.domain, http.StatusOK)
			reconcile(t, app)
			current = snapshot(t, app, 1, 0)
			checkService(t, current, 80)
			if current.deployment.UID != initial.deployment.UID || current.service.UID != withIngress.service.UID || !reflect.DeepEqual(current.service.Spec, withIngress.service.Spec) {
				t.Error("domain-only removal damaged the retained Service/Deployment")
			}
			app = update(t, app, 0, tc.domain, http.StatusOK)
			reconcile(t, app)
			current = snapshot(t, app, 0, 0)
			if current.deployment.UID != initial.deployment.UID || len(current.deployment.Spec.Template.Spec.Containers[0].Ports) != 0 {
				t.Error("valid port removal did not retain the unexposed Deployment")
			}
		})
	}
}
