package main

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
	for _, mode := range []string{"", "admission-unavailable"} {
		t.Run(mode, func(t *testing.T) {
			run := paasctlRun(t, paasctlBuilderPackage(t), mode, false,
				"install", "--yes", "--version", testVersion, "--output", "json")
			probes := 0
			for _, call := range run.calls {
				if call.Client != "kubectl" || paasctlFlag(call.Args, "--dry-run") != "server" {
					continue
				}
				if call.Mutation {
					t.Error("admission probe must be a non-mutating server-side dry-run")
				}
				probes++
				var envelope struct {
					APIVersion string            `json:"apiVersion"`
					Kind       string            `json:"kind"`
					Metadata   metav1.ObjectMeta `json:"metadata"`
				}
				if err := json.Unmarshal([]byte(call.Body), &envelope); err != nil {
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
				if err := admission.ValidateApplication([]byte(call.Body)); err != nil {
					t.Errorf("actual paasctl admission probe rejected by real validator: %v", err)
				}
			}
			if probes != 1 {
				t.Errorf("recorded %d admission probes, want exactly one", probes)
			}
			for _, object := range run.state {
				if object["kind"] == "Application" {
					t.Error("admission dry-run persisted an Application")
				}
			}
			if mode == "" {
				if run.exit != 0 || run.result.Status != "success" {
					t.Errorf("successful admission exit=%d status=%s message=%q", run.exit, run.result.Status, run.result.Message)
				}
			} else if run.exit != 5 || run.result.Status != "error" || run.result.FailedStage != "admission" ||
				!strings.Contains(strings.ToLower(run.result.Message), "could not reach admission") {
				t.Errorf("genuine admission failure must remain explicit: exit=%d status=%s stage=%q message=%q",
					run.exit, run.result.Status, run.result.FailedStage, run.result.Message)
			}
		})
	}
}
