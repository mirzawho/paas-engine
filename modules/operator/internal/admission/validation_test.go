package admission

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestValidateApplicationInputBeforeStorage checks the approved raw admission
// contract. Kubernetes-native JSON numeric semantics apply; exact arbitrary
// precision values can be supplied as strings.
func TestValidateApplicationInputBeforeStorage(t *testing.T) {
	baseline := json.RawMessage(`{"image":"nginx:latest","resources":{"cpu":"100m","memory":"64Mi"}}`)
	with := func(field, value string) json.RawMessage {
		var spec map[string]json.RawMessage
		if err := json.Unmarshal(baseline, &spec); err != nil {
			t.Fatal(err)
		}
		if value == "" {
			delete(spec, field)
		} else {
			spec[field] = json.RawMessage(value)
		}
		raw, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	network := func(domain string) json.RawMessage {
		var spec map[string]json.RawMessage
		if err := json.Unmarshal(with("port", "80"), &spec); err != nil {
			t.Fatal(err)
		}
		spec["domain"] = json.RawMessage(domain)
		raw, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	cases := []struct {
		name  string
		spec  json.RawMessage
		valid bool
	}{
		{"minimum valid application", baseline, true},
		{"CPU decimal equivalent", with("resources", `{"cpu":"0.1","memory":"64Mi"}`), true},
		{"Quantity exponent and decimal bytes", with("resources", `{"cpu":"1e-1","memory":"67108864"}`), true},
		{"registry and tag", with("image", `"ghcr.io/example.test/app:v1"`), true},
		{"registry port", with("image", `"localhost:5000/example/app:v1"`), true},
		{"image digest", with("image", `"nginx@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"`), true},
		{"image absent", with("image", ""), false},
		{"image empty", with("image", `""`), false},
		{"image null", with("image", `null`), false},
		{"image numeric", with("image", `1`), false},
		{"image malformed", with("image", `"private-image-marker invalid"`), false},
		{"image protocol", with("image", `"https://example.test/app"`), false},
		{"image uppercase repository", with("image", `"example.test/Uppercase"`), false},
		{"resources absent", with("resources", ""), false},
		{"resources null", with("resources", `null`), false},
		{"resources wrong type", with("resources", `[]`), false},
		{"CPU absent", with("resources", `{"memory":"64Mi"}`), false},
		{"memory absent", with("resources", `{"cpu":"100m"}`), false},
		{"CPU null", with("resources", `{"cpu":null,"memory":"64Mi"}`), false},
		{"memory null", with("resources", `{"cpu":"100m","memory":null}`), false},
		{"CPU empty", with("resources", `{"cpu":"","memory":"64Mi"}`), false},
		{"memory empty", with("resources", `{"cpu":"100m","memory":""}`), false},
		{"CPU numeric", with("resources", `{"cpu":0.1,"memory":"64Mi"}`), false},
		{"memory numeric", with("resources", `{"cpu":"100m","memory":67108864}`), false},
		{"CPU below", with("resources", `{"cpu":"99m","memory":"64Mi"}`), false},
		{"CPU zero", with("resources", `{"cpu":"0","memory":"64Mi"}`), false},
		{"CPU negative", with("resources", `{"cpu":"-100m","memory":"64Mi"}`), false},
		{"CPU malformed", with("resources", `{"cpu":"bad","memory":"64Mi"}`), false},
		{"memory below", with("resources", `{"cpu":"100m","memory":"63Mi"}`), false},
		{"memory zero", with("resources", `{"cpu":"100m","memory":"0"}`), false},
		{"memory negative", with("resources", `{"cpu":"100m","memory":"-64Mi"}`), false},
		{"memory custom MB unit", with("resources", `{"cpu":"100m","memory":"64MB"}`), false},
		{"port minimum", with("port", `1`), true},
		{"port maximum", with("port", `65535`), true},
		{"port null", with("port", `null`), false},
		{"port zero", with("port", `0`), false},
		{"port negative", with("port", `-1`), false},
		{"port above", with("port", `65536`), false},
		{"port fractional", with("port", `80.5`), false},
		{"port string", with("port", `"80"`), false},
		{"domain null", with("domain", `null`), true},
		{"domain empty", with("domain", `""`), true},
		{"domain valid with port", network(`"app.example.test"`), true},
		{"domain without port", with("domain", `"app.example.test"`), false},
		{"domain protocol", network(`"http://private-domain-marker.example.test"`), false},
		{"domain path", network(`"app.example.test/path"`), false},
		{"domain uppercase", network(`"App.example.test"`), false},
		{"domain wrong type", network(`1`), false},
		{"domain IPv4 literal", network(`"192.0.2.1"`), false},
		{"domain leading-zero IPv4 literal", network(`"192.000.002.001"`), false},
		{"domain IPv6 literal", network(`"2001:db8::1"`), false},
		{"domain label 63 bytes", network(`"` + strings.Repeat("a", 63) + `.test"`), true},
		{"domain label 64 bytes", network(`"` + strings.Repeat("a", 64) + `.test"`), false},
		{"domain total 253 bytes", network(`"` + strings.Repeat("a", 63) + `.` + strings.Repeat("b", 63) + `.` + strings.Repeat("c", 63) + `.` + strings.Repeat("d", 61) + `"`), true},
		{"domain total 254 bytes", network(`"` + strings.Repeat("a", 63) + `.` + strings.Repeat("b", 63) + `.` + strings.Repeat("c", 63) + `.` + strings.Repeat("d", 62) + `"`), false},
		{"empty env", with("env", `[]`), true},
		{"heterogeneous and duplicate env", with("env", `[
    {"name":"TEXT","value":"private-env-value-marker"},{"name":"EMPTY","value":""},
    {"name":"NULL","value":null},{"name":"BOOL","value":true},
    {"name":"INTEGER","value":9007199254740993},
    {"name":"EXACT","value":"9223372036854775809"},
    {"name":"EXACT_DECIMAL","value":"1.0000000000000000000000000000000001"},
    {"name":"ARRAY","value":[1,null,""]},{"name":"OBJECT","value":{"nested":true}},
    {"name":"DUP","value":1},{"name":"DUP","value":2,"secret":true,"overwrite":true}
   ]`), true},
		{"missing value ignores name", with("env", `[{"name":123,"secret":true,"overwrite":false}]`), true},
		{"missing value name absent", with("env", `[{"secret":null,"overwrite":true}]`), true},
		{"missing value secret kind still checked", with("env", `[{"secret":[]}]`), false},
		{"missing value overwrite null still checked", with("env", `[{"overwrite":null}]`), false},
		{"missing value overwrite type still checked", with("env", `[{"overwrite":"bad"}]`), false},
		{"relaxed names valid resource keys", with("env", `[{"name":"9.NAME-WITH_DASH","value":"ok"}]`), true},
		{"env null", with("env", `null`), false},
		{"env not list", with("env", `{}`), false},
		{"env item not object", with("env", `[42]`), false},
		{"env name absent", with("env", `[{"value":null}]`), false},
		{"env name null", with("env", `[{"name":null,"value":1}]`), false},
		{"env name numeric", with("env", `[{"name":1,"value":1}]`), false},
		{"env name empty", with("env", `[{"name":"","value":1}]`), false},
		{"env name equals", with("env", `[{"name":"private-name-marker=invalid","value":1}]`), false},
		{"env resource key slash", with("env", `[{"name":"A/B","value":1}]`), false},
		{"env resource key space", with("env", `[{"name":"A B","value":1}]`), false},
		{"secret all allowed scalar kinds", with("env", `[
    {"name":"A","value":1,"secret":true},{"name":"B","value":1,"secret":false},
    {"name":"C","value":1,"secret":1},{"name":"D","value":1,"secret":0.5},
    {"name":"E","value":1,"secret":"true"},{"name":"F","value":1,"secret":"1"},
    {"name":"G","value":1,"secret":null}
   ]`), true},
		{"secret array", with("env", `[{"name":"A","value":1,"secret":[]}]`), false},
		{"secret object", with("env", `[{"name":"A","value":1,"secret":{}}]`), false},
		{"overwrite false", with("env", `[{"name":"A","value":1,"overwrite":false}]`), true},
		{"overwrite null", with("env", `[{"name":"A","value":1,"overwrite":null}]`), false},
		{"overwrite string", with("env", `[{"name":"A","value":1,"overwrite":"true"}]`), false},
		{"overwrite number", with("env", `[{"name":"A","value":1,"overwrite":1}]`), false},
		{"base null", with("baseEnv", `null`), true},
		{"ConfigMap base", with("baseEnv", `{"kind":"ConfigMap","name":"shared.example"}`), true},
		{"Secret base", with("baseEnv", `{"kind":"Secret","name":"shared-base"}`), true},
		{"base wrong type", with("baseEnv", `[]`), false},
		{"base empty", with("baseEnv", `{}`), false},
		{"base kind absent", with("baseEnv", `{"name":"shared"}`), false},
		{"base name absent", with("baseEnv", `{"kind":"Secret"}`), false},
		{"base kind null", with("baseEnv", `{"kind":null,"name":"shared"}`), false},
		{"base name null", with("baseEnv", `{"kind":"Secret","name":null}`), false},
		{"base wrong kind", with("baseEnv", `{"kind":"configmap","name":"shared"}`), false},
		{"base name empty", with("baseEnv", `{"kind":"ConfigMap","name":""}`), false},
		{"base name invalid", with("baseEnv", `{"kind":"Secret","name":"Private-Base-Marker"}`), false},
		{"base foreign namespace unsupported", with("baseEnv", `{"kind":"ConfigMap","name":"shared","namespace":"another"}`), false},
		{"base current namespace unsupported", with("baseEnv", `{"kind":"Secret","name":"shared","namespace":"example-space"}`), false},
		{"base empty namespace unsupported", with("baseEnv", `{"kind":"Secret","name":"shared","namespace":""}`), false},
		{"base null namespace unsupported", with("baseEnv", `{"kind":"Secret","name":"shared","namespace":null}`), false},
		{"base namespaceRef unsupported", with("baseEnv", `{"kind":"ConfigMap","name":"shared","namespaceRef":{"name":"another"}}`), false},
		{"base kind numeric", with("baseEnv", `{"kind":1,"name":"shared"}`), false},
		{"base name numeric", with("baseEnv", `{"kind":"Secret","name":1}`), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "metadata": map[string]string{"name": "example", "namespace": "example-space"}, "spec": tc.spec})
			if err != nil {
				t.Fatal(err)
			}
			err = ValidateApplication(raw)
			if (err == nil) != tc.valid {
				t.Errorf("ValidateApplication() error=%v; valid=%v", err, tc.valid)
			}
			if err != nil {
				for _, marker := range []string{"private-image-marker", "private-env-value-marker", "private-name-marker", "private-domain-marker", "Private-Base-Marker"} {
					if strings.Contains(err.Error(), marker) {
						t.Errorf("validation error disclosed an input value marker")
					}
				}
			}
		})
	}
	for _, tc := range []struct{ name, raw string }{
		{"invalid JSON", `{"spec":`}, {"absent spec", `{}`}, {"null spec", `{"spec":null}`}, {"array spec", `{"spec":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateApplication([]byte(tc.raw)); err == nil {
				t.Error("invalid application envelope accepted")
			}
		})
	}
}
