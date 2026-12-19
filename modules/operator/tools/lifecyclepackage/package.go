package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"reflect"
	"strings"
	"time"

	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

type Options struct {
	Version         string
	SourceRevision  string
	Image           string
	Platform        string
	KubernetesMinor string
	UpgradeFrom     string
}

type Artifacts struct {
	InstallJSON  []byte
	MetadataJSON []byte
	SHA256SUMS   []byte
}

func Build(input []byte, options Options) (Artifacts, error) {
	if err := validateOptions(options); err != nil {
		return Artifacts{}, err
	}
	if len(input) == 0 || len(input) > installLimit {
		return Artifacts{}, errors.New("canonical input is empty or exceeds 8 MiB")
	}
	reader := utilyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(input)))
	var items []map[string]any
	for {
		document, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Artifacts{}, errors.New("cannot read canonical YAML")
		}
		data, err := yaml.YAMLToJSONStrict(document)
		if err != nil {
			return Artifacts{}, errors.New("canonical YAML must have unique valid keys")
		}
		if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			continue
		}
		item, err := decodeJSONObject(data)
		if err != nil {
			return Artifacts{}, err
		}
		items = append(items, item)
	}
	config, crd, err := validateResources(items, options, false)
	if err != nil {
		return Artifacts{}, err
	}
	meta, err := packageMetadata(options, config, crd)
	if err != nil {
		return Artifacts{}, err
	}
	for _, item := range items {
		applyMarkers(asMap(item["metadata"]), options)
		if item["kind"] == "Job" || item["kind"] == "Deployment" {
			template := asMap(asMap(item["spec"])["template"])
			applyMarkers(asMap(template["metadata"]), options)
			container := workloadContainer(item)
			container["imagePullPolicy"] = "IfNotPresent"
			if item["kind"] == "Job" {
				env, _ := container["env"].([]any)
				for _, name := range identityEnvironmentOrder {
					found := false
					for _, entry := range env {
						if asMap(entry)["name"] == name {
							found = true
						}
					}
					if !found {
						env = append(env, map[string]any{"name": name, "value": identityEnvironment(options)[name]})
					}
				}
				container["env"] = env
			}
		}
	}
	listMeta := map[string]any{}
	applyMarkers(listMeta, options)
	result := Artifacts{
		InstallJSON:  jsonBytes(map[string]any{"apiVersion": "v1", "kind": "List", "metadata": listMeta, "items": items}),
		MetadataJSON: jsonBytes(meta),
	}
	result.SHA256SUMS = checksumBytes(result)
	if err := validateArtifactSizes(result); err != nil {
		return Artifacts{}, err
	}
	return result, nil
}

func Verify(artifacts Artifacts, expected Options) error {
	if err := validateOptions(expected); err != nil {
		return err
	}
	if err := validateArtifactSizes(artifacts); err != nil {
		return err
	}
	if !bytes.Equal(artifacts.SHA256SUMS, checksumBytes(artifacts)) {
		return errors.New("checksums must match the exact ordered package assets")
	}
	list, err := decodeJSONObject(artifacts.InstallJSON)
	if err != nil {
		return err
	}
	if len(list) != 4 || list["apiVersion"] != "v1" || list["kind"] != "List" {
		return errors.New("install asset must be one Kubernetes v1/List")
	}
	listMeta := map[string]any{}
	applyMarkers(listMeta, expected)
	if !jsonEqual(list["metadata"], listMeta) {
		return errors.New("List lifecycle markers do not match")
	}
	raw, ok := list["items"].([]any)
	if !ok {
		return errors.New("List items must be an array")
	}
	items := make([]map[string]any, 0, len(raw))
	for _, value := range raw {
		item := asMap(value)
		if item == nil {
			return errors.New("List items must be resource objects")
		}
		items = append(items, item)
	}
	config, crd, err := validateResources(items, expected, true)
	if err != nil {
		return err
	}
	want, err := packageMetadata(expected, config, crd)
	if err != nil {
		return err
	}
	actual, err := decodeJSONObject(artifacts.MetadataJSON)
	if err != nil {
		return err
	}
	if !jsonEqual(actual, want) {
		return errors.New("metadata schema, identity, configuration or catalogue does not match")
	}
	return nil
}

const (
	installLimit  = 8 << 20
	metadataLimit = 1 << 20
	checksumLimit = 4 << 10
)

func validateArtifactSizes(a Artifacts) error {
	if len(a.InstallJSON) == 0 || len(a.InstallJSON) > installLimit ||
		len(a.MetadataJSON) == 0 || len(a.MetadataJSON) > metadataLimit ||
		len(a.SHA256SUMS) == 0 || len(a.SHA256SUMS) > checksumLimit {
		return errors.New("package assets are empty or exceed their documented size limits")
	}
	return nil
}

func checksumBytes(a Artifacts) []byte {
	return []byte(fmt.Sprintf("%x  install.json\n%x  metadata.json\n",
		sha256.Sum256(a.InstallJSON), sha256.Sum256(a.MetadataJSON)))
}

func jsonBytes(value any) []byte {
	data, _ := json.Marshal(value) // All callers use only decoded JSON or fixed JSON-compatible values.
	return append(data, '\n')
}

func jsonEqual(a, b any) bool {
	leftDecoder := json.NewDecoder(bytes.NewReader(jsonBytes(a)))
	leftDecoder.UseNumber()
	rightDecoder := json.NewDecoder(bytes.NewReader(jsonBytes(b)))
	rightDecoder.UseNumber()
	left, leftErr := decodeJSONValue(leftDecoder, 0)
	right, rightErr := decodeJSONValue(rightDecoder, 0)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

// Decode tokens rather than a struct/map directly so duplicate keys, including
// nested metadata keys, cannot silently replace earlier security-relevant values.
func decodeJSONObject(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := decodeJSONValue(decoder, 0)
	if err != nil {
		return nil, errors.New("asset must contain valid JSON with unique keys")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("asset must contain exactly one JSON object")
	}
	result := asMap(value)
	if result == nil {
		return nil, errors.New("asset must contain a JSON object")
	}
	return result, nil
}

func decodeJSONValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 128 {
		return nil, errors.New("JSON nesting limit exceeded")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		result := map[string]any{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, errors.New("invalid JSON key")
			}
			if _, exists := result[name]; exists {
				return nil, errors.New("duplicate JSON key")
			}
			value, err := decodeJSONValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			result[name] = value
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("invalid JSON object")
		}
		return result, nil
	case json.Delim('['):
		result := []any{}
		for decoder.More() {
			value, err := decodeJSONValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			result = append(result, value)
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("invalid JSON array")
		}
		return result, nil
	default:
		if _, delimiter := token.(json.Delim); delimiter {
			return nil, errors.New("unexpected JSON delimiter")
		}
		return token, nil
	}
}

func packageMetadata(options Options, config map[string]any, crd map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "jq", "-S", "-c", ".spec")
	command.Stdin = bytes.NewReader(jsonBytes(crd))
	output, err := command.Output()
	if err != nil {
		return nil, errors.New("existing jq is required to compute the Application CRD fingerprint")
	}
	repository, digest, _ := strings.Cut(options.Image, "@")
	var predecessor any
	if options.UpgradeFrom != "none" {
		predecessor = options.UpgradeFrom
	}
	return map[string]any{
		"schemaVersion": 1, "component": "operator", "version": options.Version,
		"sourceRevision": options.SourceRevision, "platform": options.Platform,
		"kubernetesMinor": options.KubernetesMinor, "scope": "all-namespaces",
		"namespace": "paas-system", "upgradeFrom": predecessor,
		"image":         map[string]any{"repository": repository, "manifestDigest": digest},
		"configuration": config, "applicationCRDSpecSHA256": fmt.Sprintf("sha256:%x", sha256.Sum256(output)),
		"resources": resourceCatalogue(),
	}, nil
}
