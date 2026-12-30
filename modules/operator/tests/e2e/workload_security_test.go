//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func assertWorkloadSecurity(t *testing.T, p corev1.PodSpec) {
	t.Helper()
	if p.AutomountServiceAccountToken == nil || *p.AutomountServiceAccountToken || (p.ServiceAccountName != "" && p.ServiceAccountName != "default") || p.HostNetwork || p.HostPID || p.HostIPC || len(p.InitContainers) != 0 || len(p.EphemeralContainers) != 0 || len(p.Containers) != 1 {
		t.Fatal("unexpected admitted Pod profile")
	}
	for _, v := range p.Volumes {
		if v.HostPath != nil {
			t.Fatal("hostPath admitted")
		}
		if v.Projected != nil {
			for _, s := range v.Projected.Sources {
				if s.ServiceAccountToken != nil {
					t.Fatal("service account token projected")
				}
			}
		}
		if v.Secret != nil {
			t.Fatal("unexpected secret volume")
		}
	}
	c := p.Containers[0]
	s := c.SecurityContext
	if s == nil || s.Privileged == nil || *s.Privileged || s.AllowPrivilegeEscalation == nil || *s.AllowPrivilegeEscalation || s.SeccompProfile == nil || s.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault || (s.Capabilities != nil && len(s.Capabilities.Add) != 0) || len(c.VolumeMounts) != 0 || len(c.VolumeDevices) != 0 {
		t.Fatal("unexpected admitted container profile")
	}
	for _, port := range c.Ports {
		if port.HostPort != 0 {
			t.Fatal("host port admitted")
		}
	}
}

func TestNginxSecurityCompatibility(t *testing.T) {
	checkNginxProfile(t, "latest", "nginx:latest")
}

func TestWorkloadTokenNotMounted(t *testing.T) {
	checkNginxProfile(t, "pinned", "nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652")
}

func checkNginxProfile(t *testing.T, variant, image string) {
	t.Helper()
	deploymentFixture(t)
	admin, _, denied, provision := clients(t)
	loading := clientcmd.NewDefaultClientConfigLoadingRules()
	loading.ExplicitPath = os.Getenv("KUBECONFIG")
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: os.Getenv("TEST_CONTEXT")}).ClientConfig()
	if err != nil {
		t.Fatal("load fixture configuration")
	}
	writer, err := dynamic.NewForConfig(actorConfig(t, cfg, "configuration-writers"))
	if err != nil {
		t.Fatal("create writer client")
	}
	ctx := t.Context()
	name := "security-" + variant
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": api.GroupVersion.String(), "kind": "Application", "metadata": map[string]any{"name": name, "namespace": "project-demo"}, "spec": map[string]any{"image": image, "port": int64(80), "resources": map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "64Mi"}, "limits": map[string]any{"cpu": "250m", "memory": "128Mi"}}}}}
	app, err := provision.Resource(apps).Namespace("project-demo").Create(ctx, obj, metav1.CreateOptions{})
	if err != nil {
		t.Fatal("create Application:", err)
	}
	// The installed Operator identity can reconcile but cannot provision
	// or change Application configuration. Use the same valid inputs.
	unauthorized := denied.Resource(apps).Namespace(app.GetNamespace())
	create := obj.DeepCopy()
	create.SetName(name + "-denied")
	if _, err := unauthorized.Create(ctx, create, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}); !apierrors.IsForbidden(err) {
		t.Fatal("unauthorized create was not forbidden")
	}
	update := app.DeepCopy()
	if err := unstructured.SetNestedField(update.Object, int64(81), "spec", "port"); err != nil {
		t.Fatal(err)
	}
	if _, err := unauthorized.Update(ctx, update, metav1.UpdateOptions{DryRun: []string{metav1.DryRunAll}}); !apierrors.IsForbidden(err) {
		t.Fatal("unauthorized update was not forbidden")
	}
	t.Log("Application creation and update denied to installed Operator identity")
	controls := schema.GroupVersionResource{Group: apps.Group, Version: apps.Version, Resource: "applicationcontrols"}
	control := &unstructured.Unstructured{Object: map[string]any{"apiVersion": api.GroupVersion.String(), "kind": "ApplicationControl", "metadata": map[string]any{"name": api.ControlName(app.GetUID()), "namespace": systemNS}, "spec": map[string]any{"applicationRef": map[string]any{"name": name, "namespace": "project-demo", "uid": string(app.GetUID())}, "intent": "running"}}}
	if _, err = provision.Resource(controls).Namespace(systemNS).Create(ctx, control, metav1.CreateOptions{}); err != nil {
		t.Fatal("create control:", err)
	}
	depName, err := operator.ResourceName(name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	owned := func(d *appsv1.Deployment, pod *corev1.Pod) bool {
		t.Helper()
		owner := metav1.GetControllerOf(d)
		if owner == nil || owner.UID != app.GetUID() || owner.Kind != "Application" || d.Spec.Template.Spec.Containers[0].Image != image || pod.Spec.Containers[0].Image != image {
			t.Fatal("unexpected workload identity or requested image")
		}
		ref := metav1.GetControllerOf(pod)
		if ref == nil || ref.Kind != "ReplicaSet" {
			return false
		}
		rs, err := admin.AppsV1().ReplicaSets(pod.Namespace).Get(ctx, ref.Name, metav1.GetOptions{})
		if err != nil || rs.UID != ref.UID || rs.Spec.Template.Spec.Containers[0].Image != image {
			return false
		}
		parent := metav1.GetControllerOf(rs)
		return parent != nil && parent.Kind == "Deployment" && parent.UID == d.UID
	}
	var admitted *corev1.Pod
	err = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := admin.AppsV1().Deployments("project-demo").Get(ctx, depName, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		assertWorkloadSecurity(t, d.Spec.Template.Spec)
		if d.Status.ObservedGeneration < d.Generation || d.Status.AvailableReplicas != 1 {
			return false, nil
		}
		pods, e := admin.CoreV1().Pods("project-demo").List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(d.Spec.Selector)})
		if e != nil {
			return false, e
		}
		for _, pod := range pods.Items {
			if pod.DeletionTimestamp != nil || len(pod.Status.ContainerStatuses) != 1 || !pod.Status.ContainerStatuses[0].Ready {
				continue
			}
			assertWorkloadSecurity(t, pod.Spec)
			if !owned(d, &pod) {
				return false, nil
			}
			id := pod.Status.ContainerStatuses[0].ImageID
			if id == "" {
				return false, nil
			}
			req, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			body, e := admin.CoreV1().RESTClient().Get().Namespace(pod.Namespace).Resource("pods").Name(pod.Name + ":80").SubResource("proxy").DoRaw(req)
			if e != nil || !strings.Contains(string(body), "Welcome to nginx") {
				return false, nil
			}
			admitted = pod.DeepCopy()
			t.Logf("image=%s runtimeImage=%s nginx HTTP response verified, token mount absent", image, id)
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		t.Fatalf("workload did not serve under security profile: %v", err)
	}
	checkNginxRestrictions(t, admin, admitted, variant)
	if _, err = writer.Resource(apps).Namespace("project-demo").Patch(ctx, name, types.MergePatchType, []byte(`{"spec":{"port":81}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal("patch Application:", err)
	}
	err = wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		d, e := admin.AppsV1().Deployments("project-demo").Get(ctx, depName, metav1.GetOptions{})
		if e != nil {
			return false, nil
		}
		assertWorkloadSecurity(t, d.Spec.Template.Spec)
		if len(d.Spec.Template.Spec.Containers[0].Ports) != 1 || d.Spec.Template.Spec.Containers[0].Ports[0].ContainerPort != 81 || d.Status.ObservedGeneration < d.Generation || d.Status.UpdatedReplicas != 1 || d.Status.AvailableReplicas != 1 || d.Status.Replicas != 1 {
			return false, nil
		}
		pods, e := admin.CoreV1().Pods("project-demo").List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(d.Spec.Selector)})
		if e != nil {
			return false, e
		}
		for _, pod := range pods.Items {
			if pod.DeletionTimestamp == nil && len(pod.Status.ContainerStatuses) == 1 && pod.Status.ContainerStatuses[0].Ready && len(pod.Spec.Containers) == 1 && len(pod.Spec.Containers[0].Ports) == 1 && pod.Spec.Containers[0].Ports[0].ContainerPort == 81 {
				assertWorkloadSecurity(t, pod.Spec)
				if !owned(d, &pod) || pod.UID == admitted.UID || pod.Status.ContainerStatuses[0].ImageID == "" {
					return false, nil
				}
				t.Logf("updated workload Pod=%s runtimeImage=%s profile verified", pod.UID, pod.Status.ContainerStatuses[0].ImageID)
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		t.Fatalf("patched workload did not converge: %v", err)
	}
}

// Compare isolated test Pods against the exact admitted nginx image. Runtime
// restrictions here are experiments, not additional user-facing settings.
func checkNginxRestrictions(t *testing.T, admin *kubernetes.Clientset, baseline *corev1.Pod, variant string) {
	t.Helper()
	ctx := t.Context()
	pods := admin.CoreV1().Pods(baseline.Namespace)
	imageID := baseline.Status.ContainerStatuses[0].ImageID
	for _, test := range []struct {
		name     string
		drop     []corev1.Capability
		readOnly bool
		writable []string
	}{
		{name: "drop-all", drop: []corev1.Capability{"ALL"}},
		{name: "drop-chown", drop: []corev1.Capability{"CHOWN"}},
		{name: "drop-setuid", drop: []corev1.Capability{"SETUID"}},
		{name: "drop-setgid", drop: []corev1.Capability{"SETGID"}},
		{name: "read-only", readOnly: true},
		{name: "cache-only", readOnly: true, writable: []string{"/var/cache/nginx"}},
		{name: "cache-and-run", readOnly: true, writable: []string{"/var/cache/nginx", "/run"}},
	} {
		c := baseline.Spec.Containers[0].DeepCopy()
		c.SecurityContext.ReadOnlyRootFilesystem = ptr(test.readOnly)
		if len(test.drop) != 0 {
			c.SecurityContext.Capabilities = &corev1.Capabilities{Drop: test.drop}
		}
		c.ImagePullPolicy = corev1.PullIfNotPresent
		var volumes []corev1.Volume
		for i, path := range test.writable {
			name := fmt.Sprintf("scratch-%d", i)
			volumes = append(volumes, corev1.Volume{Name: name, VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}})
			c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{Name: name, MountPath: path})
		}
		pod, err := pods.Create(ctx, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "restriction-" + variant + "-" + test.name, Namespace: baseline.Namespace},
			Spec:       corev1.PodSpec{AutomountServiceAccountToken: ptr(false), RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{*c}, Volumes: volumes},
		}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := pods.Delete(ctx, pod.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &pod.UID}}); err != nil {
				t.Error(err)
			}
		})
		err = wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
			current, err := pods.Get(ctx, pod.Name, metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			if len(current.Status.ContainerStatuses) != 1 {
				return false, nil
			}
			if current.UID != pod.UID || len(current.Spec.Containers) != 1 {
				t.Fatal("unexpected restriction Pod identity")
			}
			container := current.Spec.Containers[0]
			security := container.SecurityContext
			if container.Image != c.Image || security == nil || security.ReadOnlyRootFilesystem == nil || *security.ReadOnlyRootFilesystem != test.readOnly || !reflect.DeepEqual(security.Capabilities, c.SecurityContext.Capabilities) || !reflect.DeepEqual(container.VolumeMounts, c.VolumeMounts) || len(current.Spec.Volumes) != len(volumes) {
				t.Fatal("restriction profile changed during admission")
			}
			status := current.Status.ContainerStatuses[0]
			if status.ImageID == "" {
				return false, nil
			}
			if status.ImageID != imageID {
				t.Fatal("restriction test used a different image")
			}
			if status.State.Terminated != nil || test.name == "drop-setuid" || test.name == "drop-setgid" {
				data, err := pods.GetLogs(pod.Name, &corev1.PodLogOptions{TailLines: ptr(int64(60))}).DoRaw(ctx)
				if err != nil {
					return false, err
				}
				lines := strings.Split(string(data), "\n")
				for _, line := range lines {
					if !strings.Contains(line, "[emerg]") {
						continue
					}
					if status.State.Terminated == nil {
						// Nginx can leave the master alive after a worker exits.
						operation := strings.TrimPrefix(test.name, "drop-")
						if !strings.Contains(line, operation+"(") || !strings.Contains(line, "Operation not permitted") {
							continue
						}
						pid, _, found := strings.Cut(strings.TrimPrefix(strings.SplitN(line, "[emerg]", 2)[1], " "), "#")
						if !found || pid == "" {
							continue
						}
						for _, exit := range lines {
							if strings.Contains(exit, "worker process "+pid+" exited with fatal code 2") && strings.Contains(exit, "cannot be respawned") {
								t.Logf("nginx restriction=%s image=%s failed: %s worker exit", test.name, imageID, operation)
								return true, nil
							}
						}
						continue
					}
					if status.State.Terminated.ExitCode == 0 {
						continue
					}
					for _, reason := range []string{"Read-only file system", "Operation not permitted", "Permission denied"} {
						if !strings.Contains(line, reason) {
							continue
						}
						path := "other"
						for _, candidate := range []string{"/var/cache/nginx", "/var/run/nginx.pid", "/run/nginx.pid", "/etc/nginx/conf.d"} {
							if strings.Contains(line, candidate) {
								path = candidate
								break
							}
						}
						t.Logf("nginx restriction=%s image=%s failed: %s path=%s", test.name, imageID, reason, path)
						return true, nil
					}
				}
				if status.State.Terminated != nil {
					t.Fatal("restriction caused an unexplained termination")
				}
			}
			if !status.Ready {
				return false, nil
			}
			req, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			body, err := admin.CoreV1().RESTClient().Get().Namespace(pod.Namespace).Resource("pods").Name(pod.Name + ":80").SubResource("proxy").DoRaw(req)
			if err != nil || !strings.Contains(string(body), "Welcome to nginx") {
				return false, nil
			}
			t.Logf("nginx restriction=%s image=%s served HTTP", test.name, imageID)
			return true, nil
		})
		if err != nil {
			t.Fatalf("unverified restriction %s: %v", test.name, err)
		}
	}
}
