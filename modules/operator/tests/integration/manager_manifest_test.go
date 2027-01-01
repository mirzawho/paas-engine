package integration

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/controller-runtime/pkg/client"
	syaml "sigs.k8s.io/yaml"
)

func TestManagerManifest(t *testing.T) {
	data, err := exec.Command("make", "--no-print-directory", "-s", "-C", "../..", "render-manager").Output()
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
	checkManagerAccess(t, objects, name)
}

func checkManagerAccess(t *testing.T, objects map[string]unstructured.Unstructured, name string) {
	t.Helper()
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	ctx := t.Context()
	if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: systemNamespace}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	admin, err := client.New(cfg, client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ServiceAccount/" + name, "ClusterRole/" + name, "ClusterRole/" + name + "-system",
		"ClusterRoleBinding/" + name, "RoleBinding/" + name + "-system"} {
		obj := objects[key]
		if err := admin.Create(ctx, &obj); err != nil {
			t.Fatalf("install %s: %v", key, err)
		}
	}
	// Exercise the rendered bindings against the API server's actual RBAC
	// authorizer, including the namespace boundary of leader election.
	for _, check := range []struct {
		group, resource, subresource, verb, namespace, resourceName string
		allowed                                                     bool
	}{
		{api.GroupVersion.Group, "applications", "", "watch", "", "", true},
		{api.GroupVersion.Group, "applications", "status", "patch", "project", "", true},
		{"apps", "deployments", "", "create", "project", "", true},
		{"apps", "replicasets", "", "list", "project", "", true},
		{"", "pods", "", "watch", "", "", true},
		{"", "services", "", "delete", "project", "", true},
		{"admissionregistration.k8s.io", "validatingwebhookconfigurations", "", "get", "", webhook.ServiceName, true},
		{"coordination.k8s.io", "leases", "", "create", systemNamespace, "", true},
		{"coordination.k8s.io", "leases", "", "update", systemNamespace, "", true},
		{"coordination.k8s.io", "leases", "", "get", systemNamespace, "", true},
		{api.GroupVersion.Group, "applications", "", "patch", "project", "", false},
		{api.GroupVersion.Group, "applications", "", "create", "project", "", false},
		{api.GroupVersion.Group, "applications", "", "update", "project", "", false},
		{api.GroupVersion.Group, "applications", "", "delete", "project", "", false},
		{api.GroupVersion.Group, "applications", "scale", "update", "project", "", false},
		{api.GroupVersion.Group, "applications", "scale", "patch", "project", "", false},
		{"", "secrets", "", "get", systemNamespace, "", false},
		{"", "pods", "", "create", "project", "", false},
		{"", "namespaces", "", "update", "", "", false},
		{"apps", "replicasets", "", "delete", "project", "", false},
		{"rbac.authorization.k8s.io", "roles", "", "create", systemNamespace, "", false},
		{"admissionregistration.k8s.io", "validatingwebhookconfigurations", "", "get", "", "other", false},
		{"coordination.k8s.io", "leases", "", "update", "project", "", false},
	} {
		request := &authorizationv1.SubjectAccessReview{Spec: authorizationv1.SubjectAccessReviewSpec{
			User:   "system:serviceaccount:" + systemNamespace + ":" + name,
			Groups: []string{"system:authenticated", "system:serviceaccounts", "system:serviceaccounts:" + systemNamespace},
			ResourceAttributes: &authorizationv1.ResourceAttributes{
				Group: check.group, Resource: check.resource, Subresource: check.subresource, Verb: check.verb,
				Namespace: check.namespace, Name: check.resourceName,
			},
		}}
		err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
			result, err := kube.AuthorizationV1().SubjectAccessReviews().Create(ctx, request, metav1.CreateOptions{})
			if err != nil {
				return false, err
			}
			return result.Status.Allowed == check.allowed && result.Status.EvaluationError == "", nil
		})
		if err != nil {
			t.Fatalf("manager permission %+v: %v", check, err)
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
