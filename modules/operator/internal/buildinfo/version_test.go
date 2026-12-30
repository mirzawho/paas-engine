package buildinfo

import (
	"encoding/json"
	"runtime"
	"testing"
)

func TestIdentity(t *testing.T) {
	info := Current()
	if info.Version != "unknown" || info.GitCommit != "unknown" || info.BuildDate != "unknown" {
		t.Fatal("unexpected development identity")
	}
	if info.GoVersion != runtime.Version() || info.Arch != runtime.GOARCH || info.OS != runtime.GOOS {
		t.Fatal("unexpected runtime identity")
	}
	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 6 {
		t.Fatal("unexpected metadata fields")
	}
	for _, key := range []string{"version", "gitCommit", "buildDate", "goVersion", "os", "arch"} {
		if fields[key] == "" {
			t.Fatalf("missing field %s", key)
		}
	}
}
