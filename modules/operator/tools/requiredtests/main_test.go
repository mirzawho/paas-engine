package main

import "testing"

// TestFailTheRequiredTestGateWhenAnyNamedSuiteIsAbsent checks discovery only;
// command-exit propagation belongs to the CLI invocation, not this pure parser.
func TestFailTheRequiredTestGateWhenAnyNamedSuiteIsAbsent(t *testing.T) {
	required := []string{"TestRequiredOne", "TestRequiredTwo"}
	for _, tc := range []struct {
		name, listing string
		required      []string
		valid         bool
	}{
		{"all exact names with package summary", "TestRequiredOne\nTestRequiredTwo\nok example.test/operator 0.001s\n", required, true},
		{"complete final line without newline", "TestRequiredTwo\nTestRequiredOne", required, true},
		{"empty discovery", "", required, false},
		{"no discovered tests", "ok example.test/operator 0.001s [no tests to run]\n", required, false},
		{"one required name missing", "TestRequiredOne\nTestUnrelated\n", required, false},
		{"prefix is not a discovered name", "TestRequiredOneLonger\nTestRequiredTwo\n", required, false},
		{"names embedded in package summary", "ok example.test/TestRequiredOne/TestRequiredTwo 0.001s\n", required, false},
		{"two names on one line", "TestRequiredOne TestRequiredTwo\n", required, false},
		{"empty required suite configuration", "TestRequiredOne\n", nil, false},
		{"empty required name", "TestRequiredOne\n\n", []string{"TestRequiredOne", ""}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.listing, tc.required)
			if (err == nil) != tc.valid {
				t.Errorf("Verify() error=%v; valid=%v", err, tc.valid)
			}
		})
	}
}
