package main

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"

	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
)

const packageFixture = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: applications.paas.mhmirzaei.ir
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
  annotations: {example.test/preserve: fixture}
spec:
  group: paas.mhmirzaei.ir
  scope: Namespaced
  names: {kind: Application, plural: applications}
  versions:
    - name: v1alpha1
      served: true
      storage: true
      subresources: {status: {}}
      schema:
        openAPIV3Schema: {type: object, properties: {spec: {type: object}}}
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: operator-bootstrap
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: operator
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: runtime}
---
apiVersion: v1
kind: Service
metadata:
  name: operator-webhook
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: runtime}
  annotations: {example.test/preserve: fixture}
spec:
  selector: {app: operator}
  ports: [{name: https, port: 443, targetPort: 9443, protocol: TCP}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: operator-bootstrap
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
rules:
  - apiGroups: ['']
    resources: [namespaces]
    verbs: [get, create]
  - apiGroups: [admissionregistration.k8s.io]
    resources: [validatingwebhookconfigurations]
    verbs: [get, create, update, patch]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: operator-bootstrap
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
subjects: [{kind: ServiceAccount, name: operator-bootstrap, namespace: paas-system}]
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: operator-bootstrap}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: operator-bootstrap
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
rules: [{apiGroups: [''], resources: [secrets], verbs: [get, create, update, patch]}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: operator-bootstrap
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
subjects: [{kind: ServiceAccount, name: operator-bootstrap, namespace: paas-system}]
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: operator-bootstrap}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: operator
  namespace: phase1-acceptance
  labels: {paas.mhmirzaei.ir/install-stage: runtime, example.test/preserve: fixture}
  annotations: {example.test/preserve: fixture}
rules:
  - apiGroups: [paas.mhmirzaei.ir]
    resources: [applications, applications/status]
    verbs: [get, list, watch, patch, update]
  - apiGroups: [apps]
    resources: [deployments, replicasets]
    verbs: [get, list, watch, create, patch, update, delete]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: operator
  namespace: phase1-acceptance
  labels: {paas.mhmirzaei.ir/install-stage: runtime}
subjects: [{kind: ServiceAccount, name: operator, namespace: paas-system}]
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: operator}
---
apiVersion: batch/v1
kind: Job
metadata:
  name: operator-bootstrap
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: bootstrap}
spec:
  template:
    spec:
      serviceAccountName: operator-bootstrap
      restartPolicy: OnFailure
      containers:
        - name: bootstrap
          image: operator:fixture
          args: [--bootstrap-only, --namespaces=phase1-acceptance, --ingress-class=fixture]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: operator
  namespace: paas-system
  labels: {paas.mhmirzaei.ir/install-stage: runtime}
spec:
  replicas: 1
  selector: {matchLabels: {app: operator}}
  template:
    metadata: {labels: {app: operator}, annotations: {example.test/preserve: fixture}}
    spec:
      serviceAccountName: operator
      containers:
        - name: manager
          image: operator:fixture
          args: [--namespaces=phase1-acceptance, --ingress-class=fixture]
          volumeMounts: [{name: tls, mountPath: /tmp/k8s-webhook-server/serving-certs, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: operator-webhook-tls}}]
`

func decodePackage(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	decoder := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	var objects []map[string]any
	for {
		var object map[string]any
		err := decoder.Decode(&object)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal("rendered installation YAML could not be decoded")
		}
		if len(object) > 0 {
			objects = append(objects, object)
		}
	}
	return objects
}
func packageMap(value any) map[string]any { object, _ := value.(map[string]any); return object }
func packageFlag(args []any, name string) string {
	for i, arg := range args {
		s, _ := arg.(string)
		if strings.HasPrefix(s, name+"=") {
			return strings.TrimPrefix(s, name+"=")
		}
		if s == name && i+1 < len(args) {
			value, _ := args[i+1].(string)
			return value
		}
	}
	return ""
}

func TestRenderConfigurableCoordinatedInstallManifests(t *testing.T) {
	input := []byte(packageFixture)
	before := append([]byte(nil), input...)
	settings := Settings{Image: "ghcr.io/example.test/operator:phase1", Namespaces: []string{" alpha ", "beta", "alpha"}, IngressClass: "test-class"}
	output, err := Render(input, settings)
	if err != nil {
		t.Fatalf("valid package settings rejected: %v", err)
	}
	if !bytes.Equal(input, before) {
		t.Error("renderer modified its input bytes")
	}
	objects := decodePackage(t, output)
	if len(objects) == 0 {
		t.Fatal("renderer produced no installation resources")
	}
	if bytes.Contains(output, []byte("BEGIN PRIVATE KEY")) || bytes.Contains(output, []byte("BEGIN EC PRIVATE KEY")) {
		t.Error("installation output contains private key material")
	}
	original := decodePackage(t, input)
	var originalCRD map[string]any
	var originalService map[string]any
	var runtimeRules any
	for _, object := range original {
		if object["kind"] == "CustomResourceDefinition" {
			originalCRD = object
		}
		if object["kind"] == "Service" {
			originalService = object
		}
		if object["kind"] == "Role" && packageMap(object["metadata"])["namespace"] == "phase1-acceptance" {
			runtimeRules = object["rules"]
		}
	}
	roles, bindings := map[string]int{}, map[string]int{}
	workloads, crds, services := 0, 0, 0
	for _, object := range objects {
		kind, _ := object["kind"].(string)
		metadata := packageMap(object["metadata"])
		labels := packageMap(metadata["labels"])
		stage, _ := labels["paas.mhmirzaei.ir/install-stage"].(string)
		if stage != "bootstrap" && stage != "runtime" {
			t.Errorf("%s lacks an installation-stage label", kind)
		}
		switch kind {
		case "Namespace", "Secret":
			t.Errorf("package must not emit %s objects", kind)
		case "CustomResourceDefinition":
			crds++
			if !reflect.DeepEqual(object["spec"], originalCRD["spec"]) || !reflect.DeepEqual(metadata, originalCRD["metadata"]) {
				t.Error("renderer changed CRD/status schema or unrelated metadata")
			}
		case "Service":
			services++
			if !reflect.DeepEqual(object, originalService) {
				t.Error("renderer changed the system webhook Service")
			}
		case "ServiceAccount":
			if metadata["namespace"] != "paas-system" {
				t.Error("system ServiceAccount namespace changed")
			}
		case "Role":
			if stage != "runtime" {
				if metadata["namespace"] != "paas-system" {
					t.Error("bootstrap secret permissions left the system namespace")
				}
				continue
			}
			namespace, _ := metadata["namespace"].(string)
			roles[namespace]++
			if namespace != "alpha" && namespace != "beta" {
				t.Error("runtime Role outside the configured target namespaces")
			}
			if !reflect.DeepEqual(object["rules"], runtimeRules) || labels["example.test/preserve"] != "fixture" || packageMap(metadata["annotations"])["example.test/preserve"] != "fixture" {
				t.Error("runtime Role rules or unrelated metadata changed")
			}
		case "RoleBinding":
			if stage != "runtime" {
				continue
			}
			namespace, _ := metadata["namespace"].(string)
			bindings[namespace]++
			subjects, _ := object["subjects"].([]any)
			if len(subjects) != 1 {
				t.Error("runtime binding must identify the Operator ServiceAccount")
				continue
			}
			subject := packageMap(subjects[0])
			ref := packageMap(object["roleRef"])
			if subject["kind"] != "ServiceAccount" || subject["name"] != "operator" || subject["namespace"] != "paas-system" || ref["kind"] != "Role" || ref["name"] != "operator" {
				t.Error("runtime binding does not reference its namespace Role and system Operator identity")
			}
		case "ClusterRole":
			if stage != "bootstrap" {
				t.Error("runtime must use namespace-scoped Roles")
			}
		case "ClusterRoleBinding":
			ref := packageMap(object["roleRef"])
			if stage != "bootstrap" || ref["name"] == "cluster-admin" {
				t.Error("package grants unapproved runtime cluster privileges")
			}
			subjects, _ := object["subjects"].([]any)
			for _, raw := range subjects {
				subject := packageMap(raw)
				if subject["kind"] == "ServiceAccount" && subject["name"] == "operator" {
					t.Error("runtime Operator received cluster-scoped bootstrap permissions")
				}
			}
		case "Deployment", "Job":
			workloads++
			pod := packageMap(packageMap(packageMap(object["spec"])["template"])["spec"])
			containers, _ := pod["containers"].([]any)
			if len(containers) == 0 {
				t.Error("workload has no image-bearing container")
			}
			for _, raw := range containers {
				container := packageMap(raw)
				if container["image"] != settings.Image {
					t.Error("archive image and workload image are not coordinated")
				}
				args, _ := container["args"].([]any)
				if packageFlag(args, "--namespaces") != "alpha,beta" || packageFlag(args, "--ingress-class") != settings.IngressClass {
					t.Error("workload installation settings differ from normalized package settings")
				}
			}
			if kind == "Job" && (stage != "bootstrap" || pod["serviceAccountName"] != "operator-bootstrap") {
				t.Error("bootstrap workload uses runtime stage or identity")
			}
			if kind == "Deployment" {
				if stage != "runtime" || pod["serviceAccountName"] != "operator" {
					t.Error("runtime workload uses bootstrap stage or identity")
				}
				annotations := packageMap(packageMap(packageMap(object["spec"])["template"])["metadata"])["annotations"]
				if packageMap(annotations)["example.test/preserve"] != "fixture" {
					t.Error("renderer changed unrelated Pod-template metadata")
				}
			}
		}
	}
	if crds != 1 || workloads != 2 || services != 1 {
		t.Errorf("got CRDs=%d workloads=%d webhookServices=%d; expected CRD, both workloads and preserved Service", crds, workloads, services)
	}
	if !reflect.DeepEqual(roles, map[string]int{"alpha": 1, "beta": 1}) || !reflect.DeepEqual(bindings, map[string]int{"alpha": 1, "beta": 1}) {
		t.Error("renderer did not create exactly one runtime Role/RoleBinding per normalized target namespace")
	}
}

func TestRejectInvalidPackageSettings(t *testing.T) {
	valid := Settings{Image: "operator:v1", Namespaces: []string{"alpha"}, IngressClass: "test-class"}
	for _, tc := range []struct {
		name   string
		change func(*Settings)
	}{
		{"empty image", func(s *Settings) { s.Image = "" }},
		{"malformed image", func(s *Settings) { s.Image = "private-image-marker invalid" }},
		{"image protocol", func(s *Settings) { s.Image = "https://example.test/operator:v1" }},
		{"missing namespace list", func(s *Settings) { s.Namespaces = nil }},
		{"empty namespace entry", func(s *Settings) { s.Namespaces = []string{"alpha", ""} }},
		{"whitespace namespace", func(s *Settings) { s.Namespaces = []string{" "} }},
		{"invalid namespace", func(s *Settings) { s.Namespaces = []string{"private-namespace-marker/invalid"} }},
		{"namespace label too long", func(s *Settings) { s.Namespaces = []string{strings.Repeat("a", 64)} }},
		{"empty ingress class", func(s *Settings) { s.IngressClass = "" }},
		{"invalid ingress class", func(s *Settings) { s.IngressClass = "private-class-marker/invalid" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := valid
			tc.change(&settings)
			output, err := Render([]byte(packageFixture), settings)
			if err == nil {
				t.Error("invalid package settings accepted")
			}
			if len(output) != 0 {
				t.Error("invalid settings produced installation output")
			}
			if err != nil {
				for _, marker := range []string{"private-image-marker", "private-namespace-marker", "private-class-marker"} {
					if strings.Contains(err.Error(), marker) {
						t.Error("package error disclosed an input value")
					}
				}
			}
		})
	}
}
