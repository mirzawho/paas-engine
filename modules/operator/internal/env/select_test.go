package env

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// TestConvertValuesWithoutPrecisionLoss describes: Convert values without precision loss
//
// Issue #7 AC-1/2: exercise local raw-JSON conversion independently of the
// Kubernetes API. Select retains raw numeric text; this helper-level regression
// does not promise arbitrary-precision JSON numbers through the Application API.
func TestConvertValuesWithoutPrecisionLoss(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    string
		present bool
	}{
		{"missing", `{"name":"IGNORED","secret":true,"overwrite":true}`, "", false},
		{"null", `{"name":"VALUE","value":null}`, "null", true},
		{"empty string", `{"name":"VALUE","value":""}`, "", true},
		{"string", `{"name":"VALUE","value":"  keep \n text  "}`, "  keep \n text  ", true},
		{"true", `{"name":"VALUE","value":true}`, "true", true},
		{"false", `{"name":"VALUE","value":false}`, "false", true},
		{"integer", `{"name":"VALUE","value":42}`, "42", true},
		{"negative", `{"name":"VALUE","value":-2}`, "-2", true},
		{"decimal", `{"name":"VALUE","value":3.125}`, "3.125", true},
		{"large integer", `{"name":"VALUE","value":9007199254740993}`, "9007199254740993", true},
		{"array", `{"name":"VALUE","value":[1, 2]}`, "[1,2]", true},
		{"object", `{"name":"VALUE","value":{"mode": "fast"}}`, `{"mode":"fast"}`, true},
		{"nested precision", `{"name":"VALUE","value":{"items": [9007199254740993, null, ""]}}`, `{"items":[9007199254740993,null,""]}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var item Item
			if err := json.Unmarshal([]byte(tc.input), &item); err != nil {
				t.Fatal(err)
			}
			got, err := Select([]Item{item})
			if err != nil {
				t.Fatalf("Select() error = %v", err)
			}
			if !tc.present {
				if len(got) != 0 {
					t.Fatalf("missing value produced %d entries; want none", len(got))
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("Select() produced %d entries; want one", len(got))
			}
			want := Result{Name: "VALUE", Value: tc.want}
			if got[0] != want {
				t.Fatalf("Select() = %#v; want %#v", got[0], want)
			}
		})
	}
}

// TestSelectExactSecretRepresentations describes: Select exact secret representations
//
// Issue #7 AC-3: only boolean true, numeric one (including equivalent JSON numeric forms), and exact string true select Secret. Other allowed boolean/number/string/null values select ConfigMap.
func TestSelectExactSecretRepresentations(t *testing.T) {
	cases := []struct {
		name       string
		secret     string
		wantSecret bool
	}{
		{"absent", "", false},
		{"null", "null", false},
		{"boolean true", "true", true},
		{"boolean false", "false", false},
		{"integer one", "1", true},
		{"decimal one", "1.0", true},
		{"exponent one", "1e0", true},
		{"scaled one", "10e-1", true},
		{"zero", "0", false},
		{"negative one", "-1", false},
		{"other integer", "2", false},
		{"large integer", "9007199254740993", false},
		{"just above one", "1.0000000000000000000000000000000001", false},
		{"just below one", "0.9999999999999999999999999999999999", false},
		{"exact true string", `"true"`, true},
		{"one string", `"1"`, false},
		{"decimal one string", `"1.0"`, false},
		{"exponent one string", `"1e0"`, false},
		{"scaled one string", `"10e-1"`, false},
		{"beyond int64 string", `"9223372036854775809"`, false},
		{"precise decimal string", `"1.0000000000000000000000000000000001"`, false},
		{"exponent-like string", `"1.2300e+2"`, false},
		{"trailing zero string", `"123.4500"`, false},
		{"uppercase string", `"TRUE"`, false},
		{"title case string", `"True"`, false},
		{"leading space string", `" true"`, false},
		{"trailing space string", `"true "`, false},
		{"false string", `"false"`, false},
		{"empty string", `""`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"name":"VALUE","value":"fixture-only","overwrite":true`
			if tc.secret != "" {
				input += `,"secret":` + tc.secret
			}
			input += "}"
			var item Item
			if err := json.Unmarshal([]byte(input), &item); err != nil {
				t.Fatal(err)
			}
			got, err := Select([]Item{item})
			if err != nil {
				t.Fatalf("Select() error = %v", err)
			}
			want := Result{Name: "VALUE", Value: "fixture-only", Secret: tc.wantSecret, Overwrite: true}
			if len(got) != 1 || got[0] != want {
				t.Fatalf("Select() = %#v; want %#v", got, want)
			}
		})
	}
}

// TestSelectLastWinningGroupItemDeterministically describes: Select last winning group item deterministically
//
// Issue #7 AC-4/5: Secret group wins regardless of cross-group order, last within winner group supplies value and overwrite, skipped entries never win, one output per name. Consume both explicit fixture blocks from issue7 as independent input/expected fixture; repeat identical input and compare by name.
func TestSelectLastWinningGroupItemDeterministically(t *testing.T) {
	input, err := os.ReadFile("testdata/selection-input.json")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile("testdata/selection-expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtureExpected []struct {
		Name        string `json:"name"`
		Value       string `json:"value"`
		Destination string `json:"destination"`
		Overwrite   bool   `json:"overwrite"`
	}
	if err := json.Unmarshal(expected, &fixtureExpected); err != nil {
		t.Fatal(err)
	}
	fixtureWant := make(map[string]Result)
	for _, entry := range fixtureExpected {
		if entry.Destination != "Secret" && entry.Destination != "ConfigMap" {
			t.Fatalf("unexpected fixture destination %q", entry.Destination)
		}
		if _, exists := fixtureWant[entry.Name]; exists {
			t.Fatalf("duplicate expectation for %q", entry.Name)
		}
		fixtureWant[entry.Name] = Result{
			Name: entry.Name, Value: entry.Value,
			Secret: entry.Destination == "Secret", Overwrite: entry.Overwrite,
		}
	}
	cases := []struct {
		name  string
		input string
		want  map[string]Result
	}{
		{"issue fixture", string(input), fixtureWant},
		{"secret before public", `[
			{"name":"X","value":"private","secret":true,"overwrite":true},
			{"name":"X","value":"public","overwrite":false}
		]`, map[string]Result{"X": {Name: "X", Value: "private", Secret: true, Overwrite: true}}},
		{"public before secret", `[
			{"name":"X","value":"public","overwrite":true},
			{"name":"X","value":"private","secret":true,"overwrite":false}
		]`, map[string]Result{"X": {Name: "X", Value: "private", Secret: true, Overwrite: false}}},
		{"last public wins", `[
			{"name":"X","value":"first","overwrite":true},
			{"name":"Y","value":"independent"},
			{"name":"X","value":"last","overwrite":false}
		]`, map[string]Result{
			"X": {Name: "X", Value: "last", Overwrite: false},
			"Y": {Name: "Y", Value: "independent"},
		}},
		{"last secret wins", `[
			{"name":"X","value":"first","secret":1,"overwrite":false},
			{"name":"X","value":"public","overwrite":false},
			{"name":"X","value":"last","secret":"true","overwrite":true}
		]`, map[string]Result{"X": {Name: "X", Value: "last", Secret: true, Overwrite: true}}},
		{"missing values never win", `[
			{"name":"X","value":"kept","overwrite":false},
			{"name":"X","secret":true,"overwrite":true},
			{"name":"SKIPPED","overwrite":true}
		]`, map[string]Result{"X": {Name: "X", Value: "kept", Overwrite: false}}},
		{"empty list", `[]`, map[string]Result{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var items []Item
			if err := json.Unmarshal([]byte(tc.input), &items); err != nil {
				t.Fatal(err)
			}
			for repetition := 0; repetition < 25; repetition++ {
				got, err := Select(items)
				if err != nil {
					t.Fatalf("Select() error = %v", err)
				}
				byName := make(map[string]Result)
				for _, entry := range got {
					if _, exists := byName[entry.Name]; exists {
						t.Fatalf("Select() returned duplicate name %q", entry.Name)
					}
					byName[entry.Name] = entry
				}
				if !reflect.DeepEqual(byName, tc.want) {
					t.Fatalf("Select() by name = %#v; want %#v", byName, tc.want)
				}
			}
		})
	}
}

// TestPreserveNumericLookingStringContents describes: Preserve numeric looking string contents
//
// Owner-approved 2026-12-16 numeric contract: preserve decoded string contents without numeric reinterpretation, including beyond-int64 integer text, high-precision decimal text, exponent-like text, trailing zeros, escaped content and supported nested array/object strings. Top-level strings become their decoded content; containers follow existing compact JSON serialization, compared semantically without imposing source escaping or object key order. Numeric-looking secret strings remain ConfigMap except exact string true. Retain ordinary numeric conversion and all existing secret-selection/precedence regressions.
func TestPreserveNumericLookingStringContents(t *testing.T) {
	cases := []struct {
		name, input, want string
		container         bool
	}{
		{"large integer", `"9223372036854775809"`, "9223372036854775809", false},
		{"precise decimal", `"1.0000000000000000000000000000000001"`, "1.0000000000000000000000000000000001", false},
		{"exponent-like", `"1.2300e+2"`, "1.2300e+2", false},
		{"trailing zeros", `"123.4500"`, "123.4500", false},
		{"escaped content", `"\u03bb \"quoted\" \\ path\nline"`, "λ \"quoted\" \\ path\nline", false},
		{"equivalent escaping", `"λ \u0022quoted\u0022 \u005c path\u000aline"`, "λ \"quoted\" \\ path\nline", false},
		{"not boolean", `"true"`, "true", false},
		{"not null", `"null"`, "null", false},
		{"empty string", `""`, "", false},
		{"nested array", `[
			"9223372036854775809", "1.0000000000000000000000000000000001",
			{"exponent":"1.2300e+2","trailing":"123.4500","escaped":"\u03bb \"quoted\" \\ path\nline"},
			42, true, null, ""
		]`, `["9223372036854775809","1.0000000000000000000000000000000001",
			{"escaped":"λ \u0022quoted\u0022 \u005c path\u000aline","trailing":"123.4500","exponent":"1.2300e+2"},
			42,true,null,""]`, true},
		{"nested object", `{
			"1.2300e+2":{"items":["9223372036854775809","1.0000000000000000000000000000000001","1.2300e+2","123.4500"]},
			"escaped":"\u03bb \"quoted\" \\ path\nline", "control":[false, null, ""]
		}`, `{"control":[false,null,""],"escaped":"λ \u0022quoted\u0022 \u005c path\u000aline",
			"1.2300e+2":{"items":["9223372036854775809","1.0000000000000000000000000000000001","1.2300e+2","123.4500"]}}`, true},
	}
	decode := func(t *testing.T, raw string) any {
		t.Helper()
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, tc := range cases {
		for _, secret := range []bool{false, true} {
			destination := "ConfigMap"
			if secret {
				destination = "Secret"
			}
			t.Run(tc.name+"/"+destination, func(t *testing.T) {
				rawFlag := json.RawMessage("false")
				if secret {
					rawFlag = json.RawMessage("true")
				}
				got, err := Select([]Item{{Name: "VALUE", Value: json.RawMessage(tc.input), Secret: rawFlag, Overwrite: true}})
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 {
					t.Fatalf("Select() produced %d entries; want one", len(got))
				}
				if got[0].Name != "VALUE" || got[0].Secret != secret || !got[0].Overwrite {
					t.Fatalf("selection metadata = %#v", got[0])
				}
				if !tc.container {
					if got[0].Value != tc.want {
						t.Errorf("decoded string = %q; want %q", got[0].Value, tc.want)
					}
					return
				}
				var compact bytes.Buffer
				if err := json.Compact(&compact, []byte(got[0].Value)); err != nil {
					t.Fatal(err)
				}
				if compact.String() != got[0].Value {
					t.Error("container value is not compact JSON")
				}
				if !reflect.DeepEqual(decode(t, got[0].Value), decode(t, tc.want)) {
					t.Errorf("container semantics = %s; want %s", got[0].Value, tc.want)
				}
			})
		}
	}
}
