package admission

import (
	"bytes"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
	netutils "k8s.io/utils/net"
)

// ValidateApplication checks the raw admission object before persistence.
// Errors identify fields without reproducing potentially confidential values.
func ValidateApplication(raw []byte) error {
	application, err := object(raw, "Application")
	if err != nil {
		return err
	}
	spec, err := object(application["spec"], "spec")
	if err != nil {
		return err
	}
	image, err := requiredString(spec["image"], "spec.image")
	if err != nil {
		return err
	}
	if _, err := reference.ParseNormalizedNamed(image); err != nil {
		return errors.New("spec.image must be a valid Docker image reference")
	}
	resources, err := object(spec["resources"], "spec.resources")
	if err != nil {
		return err
	}
	for _, rule := range []struct{ field, minimum string }{{"cpu", "100m"}, {"memory", "64Mi"}} {
		path := "spec.resources." + rule.field
		text, err := requiredString(resources[rule.field], path)
		if err != nil {
			return err
		}
		quantity, err := resource.ParseQuantity(text)
		if err != nil || quantity.Cmp(resource.MustParse(rule.minimum)) < 0 {
			return fmt.Errorf("%s must be a valid Quantity at or above its minimum", path)
		}
	}
	var port int64
	if rawPort, exists := spec["port"]; exists {
		if err := json.Unmarshal(rawPort, &port); err != nil || port < 1 || port > 65535 {
			return errors.New("spec.port must be an integer from 1 to 65535")
		}
	}
	if rawDomain, exists := spec["domain"]; exists {
		var domain string
		if err := json.Unmarshal(rawDomain, &domain); err != nil {
			return errors.New("spec.domain must be a hostname string or null")
		}
		if domain != "" {
			valid := netutils.ParseIPSloppy(domain) == nil && len(validation.IsDNS1123Subdomain(domain)) == 0
			for _, label := range strings.Split(domain, ".") {
				valid = valid && len(validation.IsDNS1123Label(label)) == 0
			}
			if !valid || port == 0 {
				return errors.New("nonempty spec.domain must be a valid hostname and requires a port")
			}
		}
	}
	if rawEnv, exists := spec["env"]; exists {
		var items []json.RawMessage
		if err := json.Unmarshal(rawEnv, &items); err != nil || bytes.Equal(bytes.TrimSpace(rawEnv), []byte("null")) {
			return errors.New("spec.env must be an ordered list")
		}
		for i, rawItem := range items {
			path := fmt.Sprintf("spec.env[%d]", i)
			item, err := object(rawItem, path)
			if err != nil {
				return err
			}
			if _, exists := item["value"]; exists {
				name, err := requiredString(item["name"], path+".name")
				if err != nil {
					return err
				}
				if len(validation.IsRelaxedEnvVarName(name)) != 0 || len(validation.IsConfigMapKey(name)) != 0 {
					return fmt.Errorf("%s.name must be valid as an environment name and resource key", path)
				}
			}
			if rawSecret, exists := item["secret"]; exists {
				secret := bytes.TrimSpace(rawSecret)
				if len(secret) == 0 || secret[0] == '[' || secret[0] == '{' {
					return fmt.Errorf("%s.secret must be boolean, number, string, or null", path)
				}
			}
			if rawOverwrite, exists := item["overwrite"]; exists {
				overwrite := bytes.TrimSpace(rawOverwrite)
				if !bytes.Equal(overwrite, []byte("true")) && !bytes.Equal(overwrite, []byte("false")) {
					return fmt.Errorf("%s.overwrite must be boolean", path)
				}
			}
		}
	}
	if rawBase, exists := spec["baseEnv"]; exists && !bytes.Equal(bytes.TrimSpace(rawBase), []byte("null")) {
		base, err := object(rawBase, "spec.baseEnv")
		if err != nil {
			return err
		}
		for key := range base {
			if key != "kind" && key != "name" {
				return errors.New("spec.baseEnv supports only kind and name")
			}
		}
		kind, err := requiredString(base["kind"], "spec.baseEnv.kind")
		if err != nil {
			return err
		}
		if kind != "ConfigMap" && kind != "Secret" {
			return errors.New("spec.baseEnv.kind must be ConfigMap or Secret")
		}
		name, err := requiredString(base["name"], "spec.baseEnv.name")
		if err != nil {
			return err
		}
		if len(validation.IsDNS1123Subdomain(name)) != 0 {
			return errors.New("spec.baseEnv.name must be a DNS subdomain")
		}
	}
	return nil
}

func object(raw json.RawMessage, field string) (map[string]json.RawMessage, error) {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil, fmt.Errorf("%s must be an object", field)
	}
	return value, nil
}

func requiredString(raw json.RawMessage, field string) (string, error) {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || value == "" {
		return "", fmt.Errorf("%s must be a nonempty string", field)
	}
	return value, nil
}
