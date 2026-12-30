//go:build e2e

package e2e

import (
	"context"
	"os"
	"os/exec"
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
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"
)

func bundleWriter(t *testing.T) dynamic.Interface {
	t.Helper()
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("TEST_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	writer, err := dynamic.NewForConfig(actorConfig(t, cfg, "configuration-writers"))
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

func TestBundleInstall(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	path := os.Getenv("INSTALL_FILE")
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
		if len(strings.Fields(results)) != 33 || strings.Contains(results, "<none>") {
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
	t.Logf("repeat apply preserved 11 objects, manager generation=%d Pod=%s restarts=%d", live.Generation, current.UID, current.Status.ContainerStatuses[0].RestartCount)
	writer := bundleWriter(t)
	for _, sample := range []string{"application_minimal", "application-internal"} {
		data, err := os.ReadFile("../../config/samples/" + sample + ".yaml")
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
		resource := provision.Resource(apps).Namespace(manifest.GetNamespace())
		app, err := resource.Create(ctx, &manifest, metav1.CreateOptions{FieldValidation: metav1.FieldValidationStrict})
		if err != nil {
			t.Fatal(err)
		}
		objects := writer.Resource(apps).Namespace(app.GetNamespace())
		waitLifecycle(t, objects, app, nil, "False", "Unknown")
		verifyAbsent(t, admin, app)
		control := provisionControl(t, provision, app, "running")
		count := int32(1)
		if sample == "application-internal" {
			count = 2
		}
		first := verifyRunning(t, admin, objects, app, control, count)
		if count == 1 {
			app = patchConfiguration(t, objects, app, `{"spec":{"port":80}}`)
			updated := verifyRunning(t, admin, objects, app, control, 1)
			if updated.UID != first.UID {
				t.Fatal("port changed Deployment identity")
			}
		}
		service := waitService(t, admin, app, 80)
		waitEndpoints(t, admin, app, service, 80)
		probe(t, app, newClientPod(t, admin, app), service, "Welcome to nginx")
		t.Logf("sample=%s generation=%d ready Service=%s HTTP verified", sample, app.GetGeneration(), service.UID)
		if sample == "application_minimal" {
			// Leave the second Application present for the same-namespace check.
			continue
		}
		if _, err := objects.Get(ctx, "web", metav1.GetOptions{}); err != nil {
			t.Fatal("first Application missing", err)
		}
		if len(rolloutPods(t, admin, app).Items) != 2 {
			t.Fatal("second Application not serving")
		}
	}
	// Release the sample name before exercising the administration guide.
	minimal, err := provision.Resource(apps).Namespace("project-demo").Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deploymentName := currentDeployment(t, admin, minimal).Name
	serviceName := waitService(t, admin, minimal, 80).Name
	uid := minimal.GetUID()
	if err := provision.Resource(apps).Namespace("project-demo").Delete(ctx, "web", metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
		t.Fatal(err)
	}
	if err := wait.PollUntilContextTimeout(ctx, time.Second, 90*time.Second, true, func(ctx context.Context) (bool, error) {
		_, err := provision.Resource(apps).Namespace("project-demo").Get(ctx, "web", metav1.GetOptions{})
		_, depErr := admin.AppsV1().Deployments("project-demo").Get(ctx, deploymentName, metav1.GetOptions{})
		_, svcErr := admin.CoreV1().Services("project-demo").Get(ctx, serviceName, metav1.GetOptions{})
		return apierrors.IsNotFound(err) && apierrors.IsNotFound(depErr) && apierrors.IsNotFound(svcErr) &&
			len(rolloutPods(t, admin, minimal).Items) == 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Log("sample deletion released owned Deployment, Pods and Service")
}

func TestUnsupportedFieldRejected(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	app := createApplication(t, provision, "unsupported-field")
	objects := bundleWriter(t).Resource(apps).Namespace(app.GetNamespace())
	control := provisionControl(t, provision, app, "running")
	before := verifyRunning(t, admin, objects, app, control, 1)
	for _, patch := range []string{
		`{"spec":{"port":80,"probe":{"readliness":{"path":"/"}}}}`,
		`{"spec":{"registrySecret":"future"}}`, `{"spec":{"envFrom":[]}}`, `{"spec":{"domain":"example.test"}}`,
		`{"spec":{"state":"running"}}`, `{"spec":{"replicas":0}}`,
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
	after := verifyRunning(t, admin, objects, app, control, 1)
	if after.UID != before.UID || after.Generation != before.Generation {
		t.Fatal("rejected update changed the Deployment")
	}
	t.Logf("strict typo, unsupported fields and invalid replicas rejected, generation=%d unchanged", app.GetGeneration())
}

func TestBundleOwnership(t *testing.T) {
	deploymentFixture(t)
	admin, _, _, provision := clients(t)
	ctx := t.Context()
	app := createApplication(t, provision, "collision")
	objects := bundleWriter(t).Resource(apps).Namespace(app.GetNamespace())
	app = patchConfiguration(t, objects, app, `{"spec":{"port":80}}`)
	name, err := operator.ResourceName(app.GetName(), "service")
	if err != nil {
		t.Fatal(err)
	}
	services := admin.CoreV1().Services(app.GetNamespace())
	foreign, err := services.Create(ctx, &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	control := provisionControl(t, provision, app, "running")
	waitLifecycle(t, objects, app, control, "False", "False", "OwnershipConflict")
	unchanged, err := services.Get(ctx, name, metav1.GetOptions{})
	if err != nil || unchanged.UID != foreign.UID || len(unchanged.OwnerReferences) != 0 || !reflect.DeepEqual(foreign.Spec, unchanged.Spec) {
		t.Fatal("unowned Service was changed", err)
	}
	uid := app.GetUID()
	if err := provision.Resource(apps).Namespace(app.GetNamespace()).Delete(ctx, app.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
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
