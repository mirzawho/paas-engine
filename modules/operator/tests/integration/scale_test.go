package integration

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestNativeScale(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	app := statusApplication("scale")
	app.Namespace = "admission-test"
	if err := actors.writer.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	key := client.ObjectKeyFromObject(app)
	scale := actors.scaler.SubResource("scale")
	read := func(desired, observed int32) autoscalingv1.Scale {
		t.Helper()
		var current autoscalingv1.Scale
		if err := scale.Get(ctx, app, &current); err != nil || current.Spec.Replicas != desired || current.Status.Replicas != observed || current.Status.Selector != "" || current.UID != app.UID || current.ResourceVersion == "" {
			t.Fatalf("Scale GET: %+v %v", current, err)
		}
		return current
	}
	read(1, 0)
	app.Status.Replicas = new(int32(2))
	if err := actors.operator.Status().Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	current := read(1, 2)
	stale := current.DeepCopy()
	current.Spec.Replicas = 3
	if err := scale.Update(ctx, app.DeepCopy(), client.WithSubResourceBody(&current)); err != nil {
		t.Fatal(err)
	}
	read(3, 2)
	stale.Spec.Replicas = 4
	if err := scale.Update(ctx, app.DeepCopy(), client.WithSubResourceBody(stale)); !apierrors.IsConflict(err) {
		t.Fatal("stale Scale update", err)
	}
	if err := scale.Patch(ctx, app.DeepCopy(), client.RawPatch(types.JSONPatchType, []byte(`[{"op":"test","path":"/metadata/uid","value":"stale"},{"op":"replace","path":"/spec/replicas","value":0}]`))); err == nil {
		t.Fatal("stale UID accepted")
	}
	read(3, 2)
	// Kubernetes 1.37 decodes omitted, null and explicit zero Scale counts
	// to the same typed value. Full Application null is rejected separately.
	for _, tc := range []struct {
		name, spec string
		patch      bool
		want       int32
	}{
		{"omitted", `{}`, false, 0},
		{"null", `{"replicas":null}`, false, 0},
		{"zero", `{"replicas":0}`, false, 0},
		{"negative", `{"replicas":-1}`, false, -1},
		{"fraction", `{"replicas":1.5}`, false, -1},
		{"string", `{"replicas":"2"}`, false, -1},
		{"overflow", `{"replicas":2147483648}`, false, -1},
		{"boolean", `{"replicas":true}`, false, -1},
		{"positive", `{"replicas":3}`, false, 3},
		{"maximum", `{"replicas":2147483647}`, false, 2147483647},
		{"patch zero", `{"replicas":0}`, true, 0},
		{"patch null", `{"replicas":null}`, true, 0},
		{"patch negative", `{"replicas":-1}`, true, -1},
		{"patch fraction", `{"replicas":1.5}`, true, -1},
		{"patch string", `{"replicas":"2"}`, true, -1},
		{"patch boolean", `{"replicas":true}`, true, -1},
		{"patch overflow", `{"replicas":2147483648}`, true, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before, after api.Application
			if err := actors.writer.Patch(ctx, app.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"spec":{"replicas":2}}`))); err != nil {
				t.Fatal(err)
			}
			if err := actors.writer.Get(ctx, key, &before); err != nil {
				t.Fatal(err)
			}
			path := "/apis/" + api.GroupVersion.String() + "/namespaces/" + app.Namespace + "/applications/" + app.Name + "/scale"
			// Scale clients can submit status, but it must never replace the
			// observation stored through the Application status subresource.
			const suppliedStatus = `"status":{"replicas":99,"selector":"wrong=value"}`
			body := fmt.Sprintf(`{"apiVersion":"autoscaling/v1","kind":"Scale","metadata":{"name":%q,"namespace":%q,"resourceVersion":%q},"spec":%s,%s}`, app.Name, app.Namespace, before.ResourceVersion, tc.spec, suppliedStatus)
			req := actors.rest.Put().AbsPath(path).Param("fieldValidation", "Strict").Body([]byte(body))
			if tc.patch {
				req = actors.rest.Patch(types.MergePatchType).AbsPath(path).Param("fieldValidation", "Strict").Body([]byte(`{"spec":` + tc.spec + `,` + suppliedStatus + `}`))
			}
			_, err := req.DoRaw(ctx)
			if getErr := actors.writer.Get(ctx, key, &after); getErr != nil {
				t.Fatal(getErr)
			}
			if tc.want < 0 {
				if err == nil || after.Generation != before.Generation || !reflect.DeepEqual(after.Spec, before.Spec) || !reflect.DeepEqual(after.Status, before.Status) {
					t.Fatal("invalid Scale changed stored Application", err)
				}
				read(2, 2)
				return
			}
			if err != nil || after.Generation != before.Generation+1 || after.Spec.Replicas == nil || *after.Spec.Replicas != tc.want || !reflect.DeepEqual(before.Status, after.Status) {
				t.Fatal("unexpected Scale result", err)
			}
			before.Spec.Replicas = &tc.want
			if !reflect.DeepEqual(before.Spec, after.Spec) {
				t.Fatal("Scale changed other spec fields")
			}
			read(tc.want, 2)
		})
	}
	// An ordinary merge patch removes the field. The parent default applies.
	if err := actors.writer.Patch(ctx, app.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"spec":{"replicas":null}}`))); err != nil {
		t.Fatal(err)
	}
	read(1, 2)
}

func TestKubectlApply(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	dir := t.TempDir()
	cfg := clientcmdapi.NewConfig()
	cfg.Clusters["fixture"] = &clientcmdapi.Cluster{Server: actors.cfg.Host, CertificateAuthorityData: actors.cfg.CAData}
	cfg.AuthInfos["fixture"] = &clientcmdapi.AuthInfo{ClientCertificateData: actors.cfg.CertData, ClientKeyData: actors.cfg.KeyData}
	cfg.Contexts["fixture"] = &clientcmdapi.Context{Cluster: "fixture", AuthInfo: "fixture", Namespace: "admission-test"}
	cfg.CurrentContext = "fixture"
	configPath := filepath.Join(dir, "config")
	if err := clientcmd.WriteToFile(*cfg, configPath); err != nil {
		t.Fatal(err)
	}
	// The pinned envtest binaries and isolated kubeconfig identify the local
	// disposable API server. No ambient cluster configuration is consulted.
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("KUBEBUILDER_ASSETS"), "kubectl"), append([]string{"--kubeconfig", configPath, "--context", "fixture", "--cache-dir", filepath.Join(dir, "cache")}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("kubectl %s: %v %s", args[0], err, strings.TrimSpace(string(out)))
		}
	}
	sample, err := os.ReadFile("../../config/samples/application_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "application.yaml")
	write := func(count string) {
		t.Helper()
		manifest := strings.Replace(string(sample), "namespace: project-demo", "namespace: admission-test", 1)
		manifest = strings.Replace(manifest, "name: web", "name: nginx", 1)
		if count != "" {
			manifest = strings.Replace(manifest, "spec:\n", "spec:\n  replicas: "+count+"\n", 1)
		}
		if err := os.WriteFile(file, []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want int32) api.Application {
		t.Helper()
		var obj api.Application
		if err := actors.reader.Get(ctx, client.ObjectKey{Namespace: "admission-test", Name: "nginx"}, &obj); err != nil || obj.Spec.Replicas == nil || *obj.Spec.Replicas != want {
			t.Fatalf("count %d: %v", want, err)
		}
		return obj
	}
	write("")
	run("apply", "-f", file)
	first := read(1)
	if first.Annotations["kubectl.kubernetes.io/last-applied-configuration"] == "" {
		t.Fatal("missing apply annotation")
	}
	run("apply", "-f", file)
	if next := read(1); next.Generation != first.Generation || next.UID != first.UID {
		t.Fatal("repeated apply changed identity or generation")
	}
	run("scale", "application", "nginx", "--replicas=0", "--current-replicas=1")
	read(0)
	run("apply", "-f", file)
	read(0)
	write("3")
	run("apply", "-f", file)
	read(3)
	run("scale", "application", "nginx", "--replicas=1")
	read(1)
	run("delete", "-f", file)
	run("apply", "--server-side", "-f", file)
	obj := read(3)
	if len(obj.ManagedFields) == 0 {
		t.Fatal("missing managed fields")
	}
	write("0")
	run("apply", "--server-side", "-f", file)
	read(0)
	run("delete", "-f", file)
}
