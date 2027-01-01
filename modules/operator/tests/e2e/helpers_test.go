//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"os"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"testing"
)

// Require the CI image fixture and its independently verified disposable kind cluster.
func deploymentFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_DISPOSABLE") != "true" || os.Getenv("TEST_CONTEXT") == "" || os.Getenv("TEST_CONTEXT") != os.Getenv("PAAS_RBAC_E2E_CONTEXT") || os.Getenv("OPERATOR_IMAGE") == "" || os.Getenv("OPERATOR_IMAGE") != os.Getenv("IMAGE") {
		t.Fatal("explicit disposable fixture context and loaded operator image required")
	}
}

// Controller-runtime logs an Application object alongside the lower-case
// application field. Match the exact JSON keys to avoid case-folding the two.
func matchesReconciliation(line string, target *unstructured.Unstructured, message string) bool {
	var record struct {
		ControllerObject json.RawMessage `json:"Application"`
		Msg              string          `json:"msg"`
		Namespace        string          `json:"namespace"`
		Application      string          `json:"application"`
		Generation       int64           `json:"generation"`
		ApplicationUID   string          `json:"applicationUID"`
	}
	if json.Unmarshal([]byte(line), &record) != nil || record.Msg != message || record.Namespace != target.GetNamespace() ||
		record.Application != target.GetName() || record.Generation != target.GetGeneration() {
		return false
	}
	if message == "service reconciled" || message == "application status observed" {
		return record.ApplicationUID == string(target.GetUID())
	}
	return true
}

func TestReconciliationLog(t *testing.T) {
	target := &unstructured.Unstructured{}
	target.SetNamespace("project")
	target.SetName("app")
	target.SetGeneration(2)
	target.SetUID("fixture-uid")
	var buf bytes.Buffer
	log := zap.New(zap.UseDevMode(false), zap.WriteTo(&buf)).WithValues("Application", map[string]string{"name": "app", "namespace": "project"}, "namespace", "project", "name", "app")
	log.Info("application status observed", "namespace", "project", "application", "app", "generation", int64(2), "applicationUID", "fixture-uid")
	if !matchesReconciliation(buf.String(), target, "application status observed") {
		t.Fatal("could not identify the reconciled Application generation")
	}
	target.SetUID("foreign")
	if matchesReconciliation(buf.String(), target, "application status observed") {
		t.Fatal("accepted a stale Application UID")
	}
	target.SetUID("fixture-uid")
	target.SetGeneration(3)
	if matchesReconciliation(buf.String(), target, "application status observed") {
		t.Fatal("accepted a stale generation")
	}
}

func reconciliationObserver(t *testing.T, admin *kubernetes.Clientset) func(*unstructured.Unstructured, string) {
	t.Helper()
	ctx := t.Context()
	// A no-op needs a positive acknowledgement for each generation; a
	// quiet Deployment alone may mean the controller has not run yet.
	managers, err := admin.CoreV1().Pods(systemNS).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
	if err != nil || len(managers.Items) != 1 || managers.Items[0].Spec.Containers[0].Image != os.Getenv("OPERATOR_IMAGE") {
		t.Fatal("cannot verify the installed operator image")
	}
	return func(target *unstructured.Unstructured, message string) {
		t.Helper()
		err := wait.PollUntilContextTimeout(ctx, time.Second, 45*time.Second, true, func(ctx context.Context) (bool, error) {
			data, e := admin.CoreV1().Pods(systemNS).GetLogs(managers.Items[0].Name, &corev1.PodLogOptions{TailLines: ptr(int64(300))}).DoRaw(ctx)
			if e != nil {
				return false, e
			}
			for _, line := range strings.Split(string(data), "\n") {
				if matchesReconciliation(line, target, message) {
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			t.Fatalf("no reconciliation evidence for %s/%s: %v", target.GetNamespace(), target.GetName(), err)
		}
	}
}
