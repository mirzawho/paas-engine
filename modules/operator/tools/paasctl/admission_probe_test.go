package paasctl

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mirzawho/paas-engine/modules/operator/internal/admission"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Check the actual CLI request, not a reconstruction of its resource values.
// Passing the entire body also checks image, port and any optional fields against
// the real validator, without filling in omitted fields or copying its rules.
func TestAdmissionProbeMatchesRealValidator(t *testing.T) {
	for _, mode := range []string{"ok", "admission-unavailable"} {
		t.Run(mode, func(t *testing.T) {
			r := opsInstall(t, mode)
			v := r.result(t)
			probes := 0
			for _, c := range r.calls {
				if c.Client != "kubectl" || !strings.HasPrefix(c.Event, "admission-") {
					continue
				}
				probes++
				if flagValue(c.Args, "--dry-run") != "server" || c.Mutation {
					t.Error("admission probe must be a non-mutating server-side dry-run")
				}
				var envelope struct {
					APIVersion string            `json:"apiVersion"`
					Kind       string            `json:"kind"`
					Metadata   metav1.ObjectMeta `json:"metadata"`
				}
				if err := json.Unmarshal([]byte(c.Stdin), &envelope); err != nil {
					t.Fatal("admission probe must contain exactly one JSON object")
				}
				// ValidateApplication intentionally does not validate the envelope.
				if envelope.APIVersion != "paas.mhmirzaei.ir/v1alpha1" || envelope.Kind != "Application" {
					t.Error("admission probe has an invalid Application API envelope")
				}
				if envelope.Metadata.Name == "" || len(validation.IsDNS1123Subdomain(envelope.Metadata.Name)) != 0 ||
					envelope.Metadata.Namespace != "paas-system" || len(validation.IsDNS1123Label(envelope.Metadata.Namespace)) != 0 {
					t.Error("admission probe needs a valid name and the installation namespace")
				}
				if err := admission.ValidateApplication([]byte(c.Stdin)); err != nil {
					t.Errorf("actual paasctl admission probe rejected by real validator: %v", err)
				}
			}
			if probes != 1 {
				t.Errorf("recorded %d admission probes, want exactly one", probes)
			}
			for _, o := range executionMap(r.state["objects"]) {
				if executionMap(o)["kind"] == "Application" {
					t.Error("admission dry-run persisted an Application")
				}
			}
			if mode == "ok" {
				if r.exit != 0 || v.Status != "success" || !r.hasEvent("admission-accepted") {
					t.Errorf("successful admission exit=%d status=%s message=%q", r.exit, v.Status, v.Message)
				}
			} else if r.exit != 5 || v.Status != "error" || v.FailedStage != "admission" ||
				!strings.Contains(v.Message, "could not reach trusted admission") || !r.hasEvent("admission-failed") {
				t.Errorf("genuine admission failure must remain explicit: exit=%d status=%s stage=%q message=%q",
					r.exit, v.Status, v.FailedStage, v.Message)
			}
		})
	}
}
