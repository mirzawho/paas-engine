package env

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestConvertValuesWithoutPrecisionLoss describes: Convert values without precision loss
//
// Issue #7 AC-1/2: strings unchanged, bool/number text, compact JSON arrays/objects, null text, missing value skipped, empty string retained, arbitrary precision numbers preserved. Use raw JSON input independently of Kubernetes API.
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
