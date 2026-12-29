package integration

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/distribution/reference"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
	kjson "sigs.k8s.io/json"

	"github.com/mirzawho/paas-engine/modules/operator/tests/integration/v1alpha1"
)

// checkSpec tests the admission boundary, including the fields invisible to CEL.
// Use the original JSON for presence checks because Go pointers lose explicit null.
func checkSpec(raw []byte) string {
	if !utf8.Valid(raw) {
		return "invalid UTF-8"
	}
	var obj struct {
		APIVersion string          `json:"apiVersion"`
		Kind       string          `json:"kind"`
		Metadata   json.RawMessage `json:"metadata"`
		Spec       json.RawMessage `json:"spec"`
	}
	if problems, err := kjson.UnmarshalStrict(raw, &obj); err != nil || len(problems) != 0 {
		return "invalid or unknown object field"
	}
	// Strict decoding must see the preserved input, including a removed
	// inline field even when its value is null or the entry has no value.
	var spec v1alpha1.Spec
	if problems, err := kjson.UnmarshalStrict(obj.Spec, &spec); err != nil || len(problems) > 0 {
		return "invalid or unknown spec field"
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(obj.Spec, &fields) != nil {
		return "invalid spec"
	}
	for _, name := range []string{"port", "probe", "replicas", "env", "envFrom"} {
		if string(fields[name]) == "null" {
			return "unexpected null field"
		}
	}
	if spec.Probe != nil {
		var probe map[string]json.RawMessage
		if json.Unmarshal(fields["probe"], &probe) != nil || string(probe["startup"]) == "null" || string(probe["readiness"]) == "null" {
			return "invalid probe"
		}
	}
	if spec.EnvFrom != nil {
		var sources []map[string]json.RawMessage
		if json.Unmarshal(fields["envFrom"], &sources) != nil {
			return "invalid envFrom"
		}
		for _, source := range sources {
			if string(source["secretRef"]) == "null" || string(source["configMapRef"]) == "null" {
				return "invalid envFrom"
			}
		}
	}
	if _, err := reference.ParseNormalizedNamed(spec.Image); err != nil {
		return "invalid image"
	}
	// The experiment exercises the approved request floors. Limits have no
	// independent minimum and may equal or exceed the corresponding request.
	for _, pair := range []struct {
		request, limit, floor string
	}{
		{spec.Resources.Requests.CPU, spec.Resources.Limits.CPU, "100m"},
		{spec.Resources.Requests.Memory, spec.Resources.Limits.Memory, "64Mi"},
	} {
		request, err := resource.ParseQuantity(pair.request)
		if err != nil || request.Cmp(resource.MustParse(pair.floor)) < 0 {
			return "invalid resource request"
		}
		limit, err := resource.ParseQuantity(pair.limit)
		if err != nil || limit.Sign() <= 0 || request.Cmp(limit) > 0 {
			return "invalid resource limit"
		}
	}
	var entries []map[string]json.RawMessage
	if data, ok := fields["env"]; ok && json.Unmarshal(data, &entries) != nil {
		return "invalid env"
	}
	for i, entry := range entries {
		if string(entry["overwrite"]) == "null" {
			return "invalid overwrite"
		}
		name := spec.Env[i].Name
		if len(validation.IsRelaxedEnvVarName(name)) != 0 || len(validation.IsConfigMapKey(name)) != 0 {
			return "invalid env name"
		}
		value := entry["value"]
		if len(value) > 0 && value[0] == '"' {
			var text string
			if json.Unmarshal(value, &text) != nil || strings.ContainsRune(text, 0) {
				return "invalid env text"
			}
		}
	}
	return ""
}

// installAdmission uses a temporary TLS endpoint and a fail-closed webhook.
// The control plane, certificate and listener live only for this test.
func installAdmission(t *testing.T, cfg *rest.Config, resources []string, check func(admission.Request) string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	fail := admissionv1.Fail
	sideEffects := admissionv1.SideEffectClassNone
	timeout := int32(5)
	address := "https://" + listener.Addr().String() + "/validate"
	options := envtest.WebhookInstallOptions{
		LocalServingHost: "127.0.0.1", LocalServingPort: listener.Addr().(*net.TCPAddr).Port,
		ValidatingWebhooks: []*admissionv1.ValidatingWebhookConfiguration{{
			ObjectMeta: metav1.ObjectMeta{Name: "application-test"},
			Webhooks: []admissionv1.ValidatingWebhook{{
				Name: "validate.paas.mhmirzaei.ir", AdmissionReviewVersions: []string{"v1"},
				FailurePolicy: &fail, SideEffects: &sideEffects, TimeoutSeconds: &timeout,
				ClientConfig: admissionv1.WebhookClientConfig{URL: &address},
				Rules: []admissionv1.RuleWithOperations{{
					Operations: []admissionv1.OperationType{admissionv1.Create, admissionv1.Update},
					Rule:       admissionv1.Rule{APIGroups: []string{"paas.mhmirzaei.ir"}, APIVersions: []string{"v1alpha1"}, Resources: resources},
				}},
			}},
		}},
	}
	if err := options.PrepWithoutInstalling(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := options.Cleanup(); err != nil {
			t.Error(err)
		}
	})
	handler, err := admission.StandaloneWebhook(&admission.Webhook{Handler: admission.HandlerFunc(func(_ context.Context, req admission.Request) admission.Response {
		if reason := check(req); reason != "" {
			return admission.Denied(reason)
		}
		return admission.Allowed("")
	})}, admission.StandaloneOptions{})
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() {
		done <- server.ServeTLS(listener, filepath.Join(options.LocalServingCertDir, "tls.crt"), filepath.Join(options.LocalServingCertDir, "tls.key"))
	}()
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
	})
	if err := options.Install(cfg); err != nil {
		t.Fatal(err)
	}
}
