//go:build e2e

package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"
)

func TestBundleInstall(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, writer := clients(t)
	ctx := t.Context()
	path := os.Getenv("TEST_BUNDLE_FILE")
	if path == "" {
		t.Fatal("missing verified installation file")
	}
	kubectl := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", os.Getenv("KUBECONFIG"), "--context", os.Getenv("TEST_CONTEXT")}, args...)...)
		data, err := cmd.Output()
		if err != nil {
			t.Fatal("bundle request failed", err)
		}
		return string(data)
	}
	snapshot := func() string {
		t.Helper()
		results := kubectl("get", "-f", path, "-o", "custom-columns=KIND:.kind,NAME:.metadata.name,UID:.metadata.uid", "--no-headers")
		if len(strings.Fields(results)) != 30 || strings.Contains(results, "<none>") {
			t.Fatal("missing installation identities")
		}
		return results
	}
	before := snapshot()
	manager := managerPod(t, admin)
	if len(manager.Status.ContainerStatuses) != 1 || !manager.Status.ContainerStatuses[0].Ready {
		t.Fatal("manager not ready")
	}
	deployment, err := admin.AppsV1().Deployments(systemNS).Get(ctx, serviceAccount, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	kubectl("apply", "--server-side", "--field-manager=paas-engine-install", "-f", path)
	kubectl("rollout", "status", "deployment/"+serviceAccount, "-n", systemNS, "--timeout=120s")
	live, err := admin.AppsV1().Deployments(systemNS).Get(ctx, serviceAccount, metav1.GetOptions{})
	if err != nil || live.Generation != deployment.Generation || snapshot() != before {
		t.Fatal("reapply replaced a resource or changed manager generation", err)
	}
	current := managerPod(t, admin)
	if current.UID != manager.UID || len(current.Status.ContainerStatuses) != 1 || current.Status.ContainerStatuses[0].RestartCount != manager.Status.ContainerStatuses[0].RestartCount || !current.Status.ContainerStatuses[0].Ready {
		t.Fatal("reapply restarted the manager")
	}
	t.Logf("repeat apply preserved 10 objects, manager generation=%d Pod=%s restarts=%d", live.Generation, current.UID, current.Status.ContainerStatuses[0].RestartCount)
	for _, sample := range []string{"application_minimal", "application-internal"} {
		samplePath := "../../config/samples/" + sample + ".yaml"
		data, err := os.ReadFile(samplePath)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := yaml.YAMLToJSON(data)
		if err != nil {
			t.Fatal(err)
		}
		var manifest unstructured.Unstructured
		if err := manifest.UnmarshalJSON(raw); err != nil || manifest.GetNamespace() != "project-demo" {
			t.Fatal("invalid sample", err)
		}
		resource := writer.Resource(apps).Namespace(manifest.GetNamespace())
		kubectl("--user", "fixture-writer", "apply", "-f", samplePath)
		app, err := resource.Get(ctx, manifest.GetName(), metav1.GetOptions{})
		if err != nil || app.GetAnnotations()["kubectl.kubernetes.io/last-applied-configuration"] == "" {
			t.Fatal("missing client-side apply result", err)
		}
		objects := resource
		count := int32(1)
		if sample == "application-internal" {
			count = 2
		}
		first := verifyRunning(t, admin, objects, app, count)
		pods := rolloutPods(t, admin, app)
		kubectl("--user", "fixture-writer", "apply", "-f", samplePath)
		repeated, err := resource.Get(ctx, app.GetName(), metav1.GetOptions{})
		if err != nil || repeated.GetUID() != app.GetUID() || repeated.GetGeneration() != app.GetGeneration() {
			t.Fatal("repeat apply changed the Application", err)
		}
		unchanged := verifyRunning(t, admin, objects, repeated, count)
		if unchanged.UID != first.UID || unchanged.Generation != first.Generation || !reflect.DeepEqual(unchanged.Spec.Template, first.Spec.Template) {
			t.Fatal("repeat apply replaced or rolled the Deployment")
		}
		for _, pod := range rolloutPods(t, admin, repeated).Items {
			if !containsPod(pods, pod.UID) {
				t.Fatal("repeat apply replaced a Pod")
			}
		}
		t.Logf("repeat apply preserved Application, Deployment, template and %d Pods", count)
		if count == 1 {
			stopped := scaleApplication(t, objects, app, 0)
			waitLifecycle(t, objects, stopped, "False", "True")
			kubectl("--user", "fixture-writer", "apply", "-f", samplePath)
			waitLifecycle(t, objects, stopped, "False", "True")
			if len(rolloutPods(t, admin, stopped).Items) != 0 {
				t.Fatal("omitted replicas reactivated the workload")
			}
			// Apply a valid configuration with a positive count. The previous
			// client-side apply omitted replicas, so this is an explicit resume.
			if err := unstructured.SetNestedField(manifest.Object, int64(1), "spec", "replicas"); err != nil {
				t.Fatal(err)
			}
			if err := unstructured.SetNestedField(manifest.Object, int64(80), "spec", "port"); err != nil {
				t.Fatal(err)
			}
			updatedPath := saveApplication(t, &manifest)
			kubectl("--user", "fixture-writer", "apply", "-f", updatedPath)
			app, err = resource.Get(ctx, manifest.GetName(), metav1.GetOptions{})
			if err != nil || app.GetUID() != stopped.GetUID() || app.GetGeneration() <= stopped.GetGeneration() {
				t.Fatal("positive apply did not resume the stopped Application", err)
			}
			updated := verifyRunning(t, admin, objects, app, 1)
			if updated.UID != first.UID {
				t.Fatal("port changed Deployment identity")
			}
		}
		service := waitService(t, admin, app, 80)
		waitEndpoints(t, admin, app, service, 80)
		probe(t, app, newClientPod(t, admin, app), service, "Welcome to nginx")
		t.Logf("sample=%s generation=%d ready Service=%s HTTP verified", sample, app.GetGeneration(), service.UID)
		if sample == "application_minimal" {
			// Keep the first Application present for the same-namespace check.
			continue
		}
		if _, err := objects.Get(ctx, "web", metav1.GetOptions{}); err != nil {
			t.Fatal("first Application missing", err)
		}
		if len(rolloutPods(t, admin, app).Items) != 2 {
			t.Fatal("second Application not serving")
		}
	}
	// Verify owner-based cleanup of the first sample.
	minimal, err := writer.Resource(apps).Namespace("project-demo").Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deploymentName := currentDeployment(t, admin, minimal).Name
	serviceName := waitService(t, admin, minimal, 80).Name
	uid := minimal.GetUID()
	if err := writer.Resource(apps).Namespace("project-demo").Delete(ctx, "web", metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal(err)
	}
	if err := wait.PollUntilContextTimeout(ctx, time.Second, 90*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := writer.Resource(apps).Namespace("project-demo").Get(ctx, "web", metav1.GetOptions{})
		_, depErr := admin.AppsV1().Deployments("project-demo").Get(ctx, deploymentName, metav1.GetOptions{})
		_, svcErr := admin.CoreV1().Services("project-demo").Get(ctx, serviceName, metav1.GetOptions{})
		return apierrors.IsNotFound(err) && apierrors.IsNotFound(depErr) && apierrors.IsNotFound(svcErr) &&
			len(rolloutPods(t, admin, minimal).Items) == 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Log("sample deletion released owned Deployment, Pods and Service")
	checkServerSideApply(t, writer.Resource(apps).Namespace("project-demo"), kubectl)
}

func containsPod(list *corev1.PodList, uid types.UID) bool {
	for _, pod := range list.Items {
		if pod.UID == uid {
			return true
		}
	}
	return false
}

func saveApplication(t *testing.T, app *unstructured.Unstructured) string {
	t.Helper()
	data, err := yaml.Marshal(app.Object)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "application.yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func checkServerSideApply(t *testing.T, objects dynamic.ResourceInterface, kubectl func(...string) string) {
	t.Helper()
	ctx := t.Context()
	manifest := applicationManifest("server-side", "project-demo", map[string]any{"replicas": int64(0)})
	apply := func() *unstructured.Unstructured {
		t.Helper()
		kubectl("--user", "fixture-writer", "apply", "--server-side", "--field-manager=fixture-apply", "-f", saveApplication(t, manifest))
		app, err := objects.Get(ctx, manifest.GetName(), metav1.GetOptions{})
		if err != nil || len(app.GetManagedFields()) == 0 {
			t.Fatal("missing server-side apply result", err)
		}
		return app
	}
	stopped := apply()
	waitLifecycle(t, objects, stopped, "False", "True")
	if err := unstructured.SetNestedField(manifest.Object, int64(1), "spec", "replicas"); err != nil {
		t.Fatal(err)
	}
	started := apply()
	if started.GetUID() != stopped.GetUID() || started.GetGeneration() <= stopped.GetGeneration() {
		t.Fatal("server-side apply did not update the same Application")
	}
	waitLifecycle(t, objects, started, "True", "False")
	if err := unstructured.SetNestedField(manifest.Object, int64(2), "spec", "replicas"); err != nil {
		t.Fatal(err)
	}
	raw, err := manifest.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := objects.Patch(ctx, manifest.GetName(), types.ApplyPatchType, raw, metav1.PatchOptions{FieldManager: "fixture-other"}); !apierrors.IsConflict(err) {
		t.Fatal("expected a server-side apply ownership conflict", err)
	}
	waitLifecycle(t, objects, started, "True", "False")
	uid := started.GetUID()
	if err := objects.Delete(ctx, started.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal(err)
	}
	t.Log("server-side apply create, update, managed fields and conflict preservation verified")
}

func TestUnsupportedFieldRejected(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, writer := clients(t)
	app := createApplication(t, writer, "unsupported-field")
	objects := writer.Resource(apps).Namespace(app.GetNamespace())
	before := verifyRunning(t, admin, objects, app, 1)
	for _, patch := range []string{
		`{"spec":{"port":80,"probe":{"readliness":{"path":"/"}}}}`,
		`{"spec":{"registrySecret":"future"}}`, `{"spec":{"envFrom":[]}}`, `{"spec":{"domain":"example.test"}}`,
		`{"spec":{"state":"running"}}`, `{"spec":{"replicas":-1}}`, `{"spec":{"replicas":2147483648}}`, `{"spec":{"replicas":"2"}}`,
	} {
		_, err := objects.Patch(t.Context(), app.GetName(), types.MergePatchType, []byte(patch), metav1.PatchOptions{FieldValidation: metav1.FieldValidationStrict})
		if !apierrors.IsBadRequest(err) && !apierrors.IsInvalid(err) {
			t.Fatal("expected strict validation rejection", err)
		}
		current, err := objects.Get(t.Context(), app.GetName(), metav1.GetOptions{})
		if err != nil || current.GetUID() != app.GetUID() || current.GetGeneration() != app.GetGeneration() || !reflect.DeepEqual(current.Object["spec"], app.Object["spec"]) {
			t.Fatal("invalid update changed the stored Application", err)
		}
	}
	after := verifyRunning(t, admin, objects, app, 1)
	if after.UID != before.UID || after.Generation != before.Generation {
		t.Fatal("rejected update changed the Deployment")
	}
	t.Logf("strict typo, unsupported fields and invalid replicas rejected, generation=%d unchanged", app.GetGeneration())
}

func TestBundleOwnership(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, writer := clients(t)
	ctx := t.Context()
	const ns = "project-demo"
	name, err := operator.ResourceName("collision", "service")
	if err != nil {
		t.Fatal(err)
	}
	services := admin.CoreV1().Services(ns)
	foreign, err := services.Create(ctx, &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	app := createApplicationIn(t, writer, "collision", ns, map[string]any{"port": int64(80)})
	objects := writer.Resource(apps).Namespace(ns)
	waitLifecycle(t, objects, app, "False", "False", "OwnershipConflict")
	unchanged, err := services.Get(ctx, name, metav1.GetOptions{})
	if err != nil || unchanged.UID != foreign.UID || len(unchanged.OwnerReferences) != 0 || !reflect.DeepEqual(foreign.Spec, unchanged.Spec) {
		t.Fatal("unowned Service was changed", err)
	}
	uid := app.GetUID()
	if err := writer.Resource(apps).Namespace(app.GetNamespace()).Delete(ctx, app.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal(err)
	}
	if err := wait.PollUntilContextTimeout(ctx, time.Second, 60*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := objects.Get(ctx, app.GetName(), metav1.GetOptions{})
		return apierrors.IsNotFound(err), nil
	}); err != nil {
		t.Fatal(err)
	}
	retained, err := services.Get(ctx, name, metav1.GetOptions{})
	if err != nil || retained.UID != foreign.UID || len(retained.OwnerReferences) != 0 || !reflect.DeepEqual(retained.Spec, foreign.Spec) {
		t.Fatal("deletion changed foreign Service", err)
	}
	t.Logf("OwnershipConflict preserved unowned Service %s through Application deletion", foreign.UID)
}
