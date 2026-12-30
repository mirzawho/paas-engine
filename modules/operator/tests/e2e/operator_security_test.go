//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
)

func managerPod(t *testing.T, admin *kubernetes.Clientset) *corev1.Pod {
	t.Helper()
	pods, err := admin.CoreV1().Pods(systemNS).List(t.Context(), metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=paas-engine-operator"})
	if err != nil || len(pods.Items) != 1 {
		t.Fatal("expected one manager Pod")
	}
	return &pods.Items[0]
}

func TestOperatorSecurityContext(t *testing.T) {
	admin, _, _, _ := clients(t)
	p := managerPod(t, admin)
	s := p.Spec.SecurityContext
	if s == nil || s.RunAsNonRoot == nil || !*s.RunAsNonRoot || s.RunAsUser == nil || *s.RunAsUser != 65532 || s.RunAsGroup == nil || *s.RunAsGroup != 65532 || s.SeccompProfile == nil || s.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
		t.Fatal("unexpected Pod security context")
	}
	if p.Spec.HostNetwork || p.Spec.HostPID || p.Spec.HostIPC || p.Spec.ServiceAccountName != serviceAccount || p.Spec.TerminationGracePeriodSeconds == nil || *p.Spec.TerminationGracePeriodSeconds != 40 || len(p.Spec.Containers) != 1 || len(p.Spec.InitContainers) != 0 {
		t.Fatal("unexpected Pod isolation or termination configuration")
	}
	c := p.Spec.Containers[0]
	if os.Getenv("IMAGE") == "" || c.Image != os.Getenv("IMAGE") {
		t.Fatal("manager Pod does not use the fixture image")
	}
	sc := c.SecurityContext
	if sc == nil || sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation || sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem || (sc.Privileged != nil && *sc.Privileged) || sc.Capabilities == nil || len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" || len(sc.Capabilities.Add) != 0 {
		t.Fatal("unexpected container security context")
	}
	for _, r := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		request, limit := c.Resources.Requests[r], c.Resources.Limits[r]
		if request.IsZero() || limit.IsZero() {
			t.Fatal("missing manager resource bounds")
		}
	}
	if len(p.Spec.Volumes) != 2 || len(c.VolumeMounts) != 2 {
		t.Fatal("unexpected manager volumes")
	}
	cert, token := false, false
	for _, v := range p.Spec.Volumes {
		if v.Name == "admission" && v.Secret != nil && v.Secret.SecretName == "paas-engine-webhook-tls" {
			cert = true
		} else if v.Projected != nil && strings.HasPrefix(v.Name, "kube-api-access-") {
			for _, source := range v.Projected.Sources {
				if source.ServiceAccountToken != nil {
					token = true
				}
			}
		} else {
			t.Fatal("unexpected manager volume")
		}
	}
	if !cert || !token {
		t.Fatal("missing admission certificate or API token volume")
	}
	for _, m := range c.VolumeMounts {
		if !m.ReadOnly {
			t.Fatalf("unexpected writable mount %s", m.MountPath)
		}
	}
	if len(p.Status.ContainerStatuses) != 1 {
		t.Fatal("missing manager status")
	}
	status := p.Status.ContainerStatuses[0]
	if status.ImageID == "" {
		t.Fatal("missing runtime image ID")
	}
	t.Logf("runtime image ID: %s", status.ImageID)
	if status.User == nil || status.User.Linux == nil {
		t.Fatal("runtime did not report initial process identity")
	}
	t.Logf("initial process uid=%d gid=%d", status.User.Linux.UID, status.User.Linux.GID)
	if status.User.Linux.UID != 65532 || status.User.Linux.GID != 65532 {
		t.Fatal("unexpected process identity")
	}
}

func TestOperatorReadOnlyFilesystem(t *testing.T) {
	admin, _, _, _ := clients(t)
	original := managerPod(t, admin)
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "manager-invalid-path-", Namespace: systemNS}, Spec: *original.Spec.DeepCopy()}
	p.Spec.RestartPolicy = corev1.RestartPolicyNever
	p.Spec.Containers[0].Args = []string{"--admission-cert-dir=/tmp/nonexistent"}
	p.Spec.Containers[0].LivenessProbe = nil
	p.Spec.Containers[0].ReadinessProbe = nil
	created, err := admin.CoreV1().Pods(systemNS).Create(t.Context(), p, metav1.CreateOptions{})
	if err != nil {
		t.Fatal("create invalid-path Pod")
	}
	defer admin.CoreV1().Pods(systemNS).Delete(context.Background(), created.Name, metav1.DeleteOptions{})
	err = wait.PollUntilContextTimeout(t.Context(), time.Second, 90*time.Second, true, func(ctx context.Context) (bool, error) {
		pod, err := admin.CoreV1().Pods(systemNS).Get(ctx, created.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if len(pod.Status.ContainerStatuses) == 0 || pod.Status.ContainerStatuses[0].State.Terminated == nil {
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		t.Fatal("invalid-path startup did not terminate")
	}
	pod, err := admin.CoreV1().Pods(systemNS).Get(t.Context(), created.Name, metav1.GetOptions{})
	if err != nil || pod.Status.ContainerStatuses[0].State.Terminated.ExitCode == 0 {
		t.Fatal("invalid-path startup succeeded")
	}
	logs, err := admin.CoreV1().Pods(systemNS).GetLogs(created.Name, &corev1.PodLogOptions{}).DoRaw(t.Context())
	if err != nil || !strings.Contains(string(logs), "cannot read admission CA bundle") {
		t.Fatal("missing bounded admission path failure")
	}
}

func TestOperatorDebugExposure(t *testing.T) {
	admin, _, _, _ := clients(t)
	p := managerPod(t, admin)
	service, err := admin.CoreV1().Services(systemNS).Get(t.Context(), "paas-engine-webhook", metav1.GetOptions{})
	if err != nil || service.Spec.Type != corev1.ServiceTypeClusterIP || len(service.Spec.ExternalIPs) != 0 || len(service.Spec.Ports) != 1 || service.Spec.Ports[0].Port != 443 || service.Spec.Ports[0].NodePort != 0 {
		t.Fatal("unexpected admission Service exposure")
	}
	proxy := func(port int, path string) error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		return admin.CoreV1().RESTClient().Get().Namespace(systemNS).Resource("pods").Name(fmt.Sprintf("%s:%d", p.Name, port)).SubResource("proxy").Suffix(path).Do(ctx).Error()
	}
	for _, path := range []string{"healthz", "readyz"} {
		if err := proxy(8081, path); err != nil {
			t.Fatalf("%s unavailable: %v", path, err)
		}
	}
	// The same proxy must reach the running health listener. A forbidden
	// response or a transport timeout is not evidence that a port is closed.
	for _, endpoint := range []struct {
		port int
		path string
	}{{8081, "debug/pprof/"}, {8081, "metrics"}, {8080, "metrics"}, {6060, "debug/pprof/"}} {
		err := proxy(endpoint.port, endpoint.path)
		if endpoint.port == 8081 {
			if !apierrors.IsNotFound(err) {
				t.Fatalf("expected missing path on health endpoint, got %s", apierrors.ReasonForError(err))
			}
		} else if err == nil || !strings.Contains(err.Error(), "connection refused") {
			t.Fatalf("expected refused connection on port %d", endpoint.port)
		}
	}
}
