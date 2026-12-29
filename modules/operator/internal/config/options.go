package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	kubevalidation "k8s.io/apimachinery/pkg/util/validation"
)

type Options struct {
	HealthAddress, AdmissionHost, CertDir, LeaderElectionID, LeaderElectionNamespace string
	AdmissionPort                                                                    int
	LeaderElection                                                                   bool
	ShutdownTimeout                                                                  time.Duration
}

func ParseOptions(args []string, output io.Writer) (Options, error) {
	var o Options
	f := flag.NewFlagSet("manager", flag.ContinueOnError)
	f.SetOutput(output)
	f.StringVar(&o.HealthAddress, "health-address", ":8081", "HTTP liveness and readiness listen address")
	f.StringVar(&o.AdmissionHost, "admission-host", "", "admission listen host (empty listens on all interfaces)")
	f.IntVar(&o.AdmissionPort, "admission-port", 9443, "admission TLS listen port")
	f.StringVar(&o.CertDir, "admission-cert-dir", "", "directory containing tls.crt, tls.key and ca.crt (required)")
	f.BoolVar(&o.LeaderElection, "leader-elect", true, "use a Kubernetes Lease for leader election (required)")
	f.StringVar(&o.LeaderElectionID, "leader-election-id", "paas-engine-operator.paas.mhmirzaei.ir", "stable Lease name")
	f.StringVar(&o.LeaderElectionNamespace, "leader-election-namespace", "paas-engine-system", "Lease namespace")
	f.DurationVar(&o.ShutdownTimeout, "shutdown-timeout", 30*time.Second, "maximum graceful shutdown duration")
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() != 0 {
		return o, errors.New("unexpected positional arguments")
	}
	return o, o.Validate()
}

func (o Options) Validate() error {
	if o.CertDir == "" {
		return errors.New("--admission-cert-dir is required")
	}
	_, port, err := net.SplitHostPort(o.HealthAddress)
	if err != nil {
		return fmt.Errorf("invalid --health-address: %w", err)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 || number == o.AdmissionPort {
		return errors.New("--health-address needs a valid port distinct from admission")
	}
	if o.AdmissionPort < 1 || o.AdmissionPort > 65535 {
		return errors.New("--admission-port must be between 1 and 65535")
	}
	if !o.LeaderElection {
		return errors.New("leader election is required")
	}
	if o.LeaderElectionID == "" || o.LeaderElectionNamespace != "paas-engine-system" {
		return errors.New("leader election requires a Lease name and namespace paas-engine-system")
	}
	if len(kubevalidation.IsDNS1123Subdomain(o.LeaderElectionID)) != 0 {
		return errors.New("--leader-election-id must be a DNS subdomain")
	}
	if o.ShutdownTimeout <= 0 {
		return errors.New("--shutdown-timeout must be positive")
	}
	return nil
}
