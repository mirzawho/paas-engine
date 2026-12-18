package operator

import (
	"errors"
	"flag"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/mirzawho/paas-engine/modules/operator/internal/networkconfig"
	"k8s.io/apimachinery/pkg/util/validation"
)

type Config struct {
	Namespaces                 []string
	AllNamespaces              bool
	IngressClassName           string
	NetworkMode                string
	TraefikHTTPEntrypoint      string
	TraefikHTTPSEntrypoint     string
	TraefikCertificateResolver string
	BootstrapOnly              bool
	CertDir                    string
	WebhookPort                int
	HealthAddress              string
	ControllerName             string
}

func ParseConfig(args []string) (Config, error) {
	var config Config
	var namespaces string
	flags := flag.NewFlagSet("operator", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&namespaces, "namespaces", "", "Comma-separated target namespaces")
	flags.BoolVar(&config.AllNamespaces, "all-namespaces", false, "Watch Applications in all namespaces")
	flags.StringVar(&config.IngressClassName, "ingress-class", "", "Ingress class name")
	flags.StringVar(&config.NetworkMode, "network-mode", "http", "Network mode")
	flags.StringVar(&config.TraefikHTTPEntrypoint, "traefik-http-entrypoint", "web", "Traefik HTTP entrypoint")
	flags.StringVar(&config.TraefikHTTPSEntrypoint, "traefik-https-entrypoint", "websecure", "Traefik HTTPS entrypoint")
	flags.StringVar(&config.TraefikCertificateResolver, "traefik-certificate-resolver", "letsencrypt", "Traefik certificate resolver")
	flags.BoolVar(&config.BootstrapOnly, "bootstrap-only", false, "Prepare namespaces and exit")
	flags.StringVar(&config.CertDir, "cert-dir", "/tmp/k8s-webhook-server/serving-certs", "Admission TLS certificate directory")
	flags.IntVar(&config.WebhookPort, "webhook-port", 9443, "Admission HTTPS port")
	flags.StringVar(&config.HealthAddress, "health-address", ":8081", "Health probe bind address")
	if err := flags.Parse(args); err != nil {
		return Config{}, errors.New("invalid operator flags")
	}
	if flags.NArg() != 0 {
		return Config{}, errors.New("operator does not accept positional arguments")
	}
	if config.NetworkMode == "" || config.TraefikHTTPEntrypoint == "" || config.TraefikHTTPSEntrypoint == "" || config.TraefikCertificateResolver == "" {
		return Config{}, errors.New("network settings must not be empty")
	}
	if err := NormalizeNetworkConfig(&config); err != nil {
		return Config{}, err
	}
	namespacesSupplied := false
	allNamespacesSupplied := false
	flags.Visit(func(value *flag.Flag) {
		switch value.Name {
		case "namespaces":
			namespacesSupplied = true
		case "all-namespaces":
			allNamespacesSupplied = true
		}
	})
	if allNamespacesSupplied && namespacesSupplied {
		return Config{}, errors.New("all-namespaces and namespaces are mutually exclusive")
	}
	if !config.AllNamespaces {
		seen := make(map[string]bool)
		for _, entry := range strings.Split(namespaces, ",") {
			name := strings.TrimSpace(entry)
			if name == "" || len(validation.IsDNS1123Label(name)) != 0 {
				return Config{}, errors.New("namespaces must contain valid nonempty namespace names")
			}
			if !seen[name] {
				config.Namespaces = append(config.Namespaces, name)
				seen[name] = true
			}
		}
	}
	config.IngressClassName = strings.TrimSpace(config.IngressClassName)
	if config.IngressClassName == "" || len(validation.IsDNS1123Subdomain(config.IngressClassName)) != 0 {
		return Config{}, errors.New("ingress-class must be a nonempty valid resource name")
	}
	if strings.TrimSpace(config.CertDir) == "" {
		return Config{}, errors.New("cert-dir must not be empty")
	}
	if config.WebhookPort < 1 || config.WebhookPort > 65535 {
		return Config{}, errors.New("webhook-port must be from 1 to 65535")
	}
	_, healthPort, err := net.SplitHostPort(config.HealthAddress)
	if err != nil {
		return Config{}, errors.New("health-address must contain a host and port")
	}
	port, err := strconv.Atoi(healthPort)
	if err != nil || port < 1 || port > 65535 {
		return Config{}, errors.New("health-address port must be from 1 to 65535")
	}
	return config, nil
}

func NormalizeNetworkConfig(config *Config) error {
	s, err := networkconfig.Normalize(networkconfig.Settings{Mode: config.NetworkMode, HTTPEntrypoint: config.TraefikHTTPEntrypoint, HTTPSEntrypoint: config.TraefikHTTPSEntrypoint, CertificateResolver: config.TraefikCertificateResolver})
	if err != nil {
		return err
	}
	config.NetworkMode, config.TraefikHTTPEntrypoint, config.TraefikHTTPSEntrypoint, config.TraefikCertificateResolver = s.Mode, s.HTTPEntrypoint, s.HTTPSEntrypoint, s.CertificateResolver
	return nil
}
