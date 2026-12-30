package integration

import (
	"bytes"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	"io"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	"os"
	"os/exec"
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/yaml"
	syaml "sigs.k8s.io/yaml"
)

func TestManagerManifest(t *testing.T) {
	data, err := exec.Command("make", "-s", "-C", "../..", "render-manager").Output()
	if err != nil {
		t.Fatal("render manager and RBAC components", err)
	}
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	objects := map[string]unstructured.Unstructured{}
	for {
		var obj unstructured.Unstructured
		if err := decoder.Decode(&obj); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		objects[obj.GetKind()+"/"+obj.GetName()] = obj
	}
	const name = "paas-engine-operator"
	const ns = "paas-engine-system"
	want := []string{"Deployment/" + name, "ServiceAccount/" + name, "ClusterRole/" + name, "ClusterRoleBinding/" + name, "ClusterRole/" + name + "-system", "RoleBinding/" + name + "-system"}
	if len(objects) != len(want) {
		t.Fatal("unexpected manager component count")
	}
	for _, key := range want {
		if _, ok := objects[key]; !ok {
			t.Fatalf("missing %s", key)
		}
	}
	var deployment appsv1.Deployment
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(objects["Deployment/"+name].Object, &deployment); err != nil {
		t.Fatal(err)
	}
	pod := deployment.Spec.Template.Spec
	sc := pod.SecurityContext
	if deployment.Namespace != ns || pod.ServiceAccountName != name || pod.HostNetwork || pod.HostPID || pod.HostIPC || sc == nil || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot || sc.RunAsUser == nil || *sc.RunAsUser != 65532 || sc.RunAsGroup == nil || *sc.RunAsGroup != 65532 || sc.SeccompProfile == nil || sc.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault || len(pod.Containers) != 1 || len(pod.InitContainers) != 0 {
		t.Fatal("unexpected manager Pod identity or isolation")
	}
	container := pod.Containers[0]
	options, err := config.ParseOptions(container.Args, io.Discard)
	if err != nil || options.CertDir != "/var/run/paas-engine/admission" || !options.LeaderElection ||
		options.HealthAddress != ":8081" || options.AdmissionPort != 9443 {
		t.Fatal("invalid manager settings", err)
	}
	c := container.SecurityContext
	if c == nil || c.AllowPrivilegeEscalation == nil || *c.AllowPrivilegeEscalation || c.ReadOnlyRootFilesystem == nil || !*c.ReadOnlyRootFilesystem || c.Capabilities == nil || len(c.Capabilities.Add) != 0 || len(c.Capabilities.Drop) != 1 || c.Capabilities.Drop[0] != "ALL" || (c.Privileged != nil && *c.Privileged) {
		t.Fatal("unexpected manager container security")
	}
	if len(pod.Volumes) != 1 || pod.Volumes[0].Secret == nil || pod.Volumes[0].Secret.SecretName != "paas-engine-webhook-tls" || len(container.VolumeMounts) != 1 || !container.VolumeMounts[0].ReadOnly || container.VolumeMounts[0].Name != pod.Volumes[0].Name || container.VolumeMounts[0].MountPath != "/var/run/paas-engine/admission" {
		t.Fatal("unexpected manager volume")
	}
	for _, key := range []string{"ClusterRoleBinding/" + name, "RoleBinding/" + name + "-system"} {
		var binding rbacv1.RoleBinding
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(objects[key].Object, &binding); err != nil {
			t.Fatal(err)
		}
		if len(binding.Subjects) != 1 || binding.Subjects[0].Kind != "ServiceAccount" || binding.Subjects[0].Name != name || binding.Subjects[0].Namespace != ns || binding.RoleRef.Kind != "ClusterRole" || binding.RoleRef.Name != binding.Name {
			t.Fatalf("unexpected binding %s", key)
		}
	}
}

// The staged document must match the installed manager policy exactly.
// Only the public CA is supplied at installation time.
func TestManagerAdmissionTemplate(t *testing.T) {
	data, err := os.ReadFile("../../config/webhook/registration.json")
	if err != nil {
		t.Fatal(err)
	}
	var got admissionv1.ValidatingWebhookConfiguration
	if err := syaml.UnmarshalStrict(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Webhooks) != 1 || got.Webhooks[0].ClientConfig.CABundle != nil {
		t.Fatal("expected a single unbound policy")
	}
	ca := servingIdentity(t, t.TempDir())
	want, err := webhook.Registration(ca)
	if err != nil {
		t.Fatal(err)
	}
	want.Kind = "ValidatingWebhookConfiguration"
	want.APIVersion = admissionv1.SchemeGroupVersion.String()
	got.Webhooks[0].ClientConfig.CABundle = ca
	if !reflect.DeepEqual(&got, want) {
		t.Fatal("installation policy differs from the manager")
	}
}
