package webhook

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

const (
	SystemNamespace = "paas-engine-system"
	ServiceName     = "paas-engine-webhook"
	ServiceDNS      = ServiceName + "." + SystemNamespace + ".svc"
	Path            = "/validate"
	Port            = 9443
)

// Registration requires the installation's public serving trust. Register it
// only after the endpoint is ready. Never embed a private key in a manifest.
func Registration(ca []byte) (*admissionv1.ValidatingWebhookConfiguration, error) {
	if _, err := roots(ca); err != nil {
		return nil, err
	}
	failure := admissionv1.Fail
	sideEffects := admissionv1.SideEffectClassNone
	timeout := int32(5)
	servicePort := int32(443)
	path := Path
	scope := admissionv1.NamespacedScope
	return &admissionv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: ServiceName},
		Webhooks: []admissionv1.ValidatingWebhook{{
			Name:                    "validate.paas.mhmirzaei.ir",
			AdmissionReviewVersions: []string{"v1"},
			FailurePolicy:           &failure,
			SideEffects:             &sideEffects,
			TimeoutSeconds:          &timeout,
			ClientConfig: admissionv1.WebhookClientConfig{
				CABundle: ca,
				Service:  &admissionv1.ServiceReference{Name: ServiceName, Namespace: SystemNamespace, Path: &path, Port: &servicePort},
			},
			Rules: []admissionv1.RuleWithOperations{{
				Operations: []admissionv1.OperationType{admissionv1.Create, admissionv1.Update},
				Rule:       admissionv1.Rule{APIGroups: []string{api.GroupVersion.Group}, APIVersions: []string{api.GroupVersion.Version}, Resources: []string{"applications"}, Scope: &scope},
			}, {
				Operations: []admissionv1.OperationType{admissionv1.Update},
				Rule:       admissionv1.Rule{APIGroups: []string{api.GroupVersion.Group}, APIVersions: []string{api.GroupVersion.Version}, Resources: []string{"applications/scale"}, Scope: &scope},
			}},
		}},
	}, nil
}

func roots(ca []byte) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid admission CA bundle")
	}
	return pool, nil
}

// NewServer checks the supplied identity before startup. Controller-runtime
// watches the files for rotation. Readiness verifies the certificate actually
// served, so an expired or untrusted replacement cannot report ready.
func NewServer(host string, port int, dir string) (webhook.Server, healthz.Checker, error) {
	if dir == "" || port < 1 || port > 65535 {
		return nil, nil, errors.New("invalid admission server configuration")
	}
	loadTrust := func() (*x509.CertPool, error) {
		data, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
		if err != nil {
			return nil, errors.New("cannot read admission CA bundle")
		}
		return roots(data)
	}
	pool, err := loadTrust()
	if err != nil {
		return nil, nil, err
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err != nil {
		return nil, nil, errors.New("cannot load admission serving certificate and key")
	}
	intermediate := x509.NewCertPool()
	for _, raw := range pair.Certificate[1:] {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return nil, nil, errors.New("invalid admission serving chain")
		}
		intermediate.AddCert(cert)
	}
	if _, err := pair.Leaf.Verify(x509.VerifyOptions{Roots: pool, Intermediates: intermediate, DNSName: ServiceDNS}); err != nil {
		return nil, nil, errors.New("admission serving certificate is not trusted for the service")
	}
	server := webhook.NewServer(webhook.Options{Host: host, Port: port, CertDir: dir})
	server.Register(Path, &admission.Webhook{Handler: Handler{}})
	address := host
	if address == "" || address == "0.0.0.0" {
		address = "127.0.0.1"
	}
	check := func(_ *http.Request) error {
		pool, err := loadTrust()
		if err != nil {
			return err
		}
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", net.JoinHostPort(address, strconv.Itoa(port)), &tls.Config{RootCAs: pool, ServerName: ServiceDNS, MinVersion: tls.VersionTLS12})
		if err != nil {
			return errors.New("admission TLS endpoint unavailable or untrusted")
		}
		return conn.Close()
	}
	return server, check, nil
}
