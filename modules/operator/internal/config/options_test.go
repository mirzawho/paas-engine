package config

import (
	"io"
	"testing"
)

func TestNoWritablePathOptions(t *testing.T) {
	for _, option := range []string{"--log-file=/tmp/log", "--data-dir=/tmp/data", "--cache-dir=/tmp/cache", "--profile=/tmp/profile"} {
		if _, err := ParseOptions([]string{"--admission-cert-dir=/readonly", option}, io.Discard); err == nil {
			t.Fatalf("accepted unsupported writable path option %s", option)
		}
	}
}

func TestOptions(t *testing.T) {
	for _, args := range [][]string{{}, {"--admission-cert-dir=x", "--admission-port=0"}, {"--admission-cert-dir=x", "--leader-election-namespace=other"}, {"--admission-cert-dir=x", "--shutdown-timeout=0"}, {"--admission-cert-dir=x", "extra"}, {"--admission-cert-dir=x", "--leader-elect=false"}, {"--admission-cert-dir=x", "--health-address=:9443"}, {"--admission-cert-dir=x", "--health-address=:0"}} {
		if _, err := ParseOptions(args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	t.Setenv("ADMISSION_CERT_DIR", "ignored")
	if _, err := ParseOptions(nil, io.Discard); err == nil {
		t.Fatal("unexpected environment fallback")
	}
	o, err := ParseOptions([]string{"--admission-cert-dir=x"}, io.Discard)
	if err != nil || !o.LeaderElection || o.AdmissionPort != 9443 || o.HealthAddress != ":8081" {
		t.Fatalf("defaults: %+v %v", o, err)
	}
}
