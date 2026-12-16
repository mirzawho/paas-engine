package acceptance

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	yaml "sigs.k8s.io/yaml/goyaml.v2"
)

type sampleContract struct {
	Name, Image, CPU, Memory, Domain string
	Port                             int
}

var phase1Samples = []sampleContract{
	{Name: "nginx", Image: "nginx:latest", CPU: "100m", Memory: "128Mi", Port: 80, Domain: "nginx.local"},
	{Name: "cathub", Image: "ghcr.io/mirzawho/cathub:latest", CPU: "500m", Memory: "512Mi", Port: 4000, Domain: "cathub.local"},
	{Name: "towaleti", Image: "ghcr.io/mirzawho/towaleti:latest", CPU: "500m", Memory: "512Mi", Port: 9000, Domain: "towaleti.local"},
}

func readAcceptanceSample(t *testing.T, contract sampleContract) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "samples", "application-"+contract.Name+".yaml"))
	if err != nil {
		t.Fatal("delivered acceptance fixture could not be read")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.SetStrict(true)
	var actual any
	if err := decoder.Decode(&actual); err != nil {
		t.Fatal("delivered acceptance fixture must be valid unambiguous YAML")
	}
	expected := map[any]any{
		"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application",
		"metadata": map[any]any{"name": contract.Name, "namespace": "phase1-acceptance"},
		"spec": map[any]any{
			"image": contract.Image, "resources": map[any]any{"cpu": contract.CPU, "memory": contract.Memory},
			"port": contract.Port, "domain": contract.Domain,
		},
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatal("delivered acceptance fixture fields or YAML types differ from the explicit issue contract")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatal("acceptance fixture must contain exactly one Application document")
	}
	return raw
}

// TestDeliveredHTTPSampleFixturesMatchTheIssueContract compares the whole actual
// YAML object, preserving native integer ports and string Quantity types.
func TestDeliveredHTTPSampleFixturesMatchTheIssueContract(t *testing.T) {
	for _, contract := range phase1Samples {
		t.Run(contract.Name, func(t *testing.T) { readAcceptanceSample(t, contract) })
	}
}
