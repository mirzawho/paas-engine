package bootstrap

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"time"

	"github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	operatorNamespace = "paas-system"
	tlsSecretName     = "operator-webhook-tls"
	webhookName       = "operator-validating-webhook"
	managedByLabel    = "app.kubernetes.io/managed-by"
	managedByValue    = "paas-engine"
)

type operationError struct {
	message string
	cause   error
}

func (e *operationError) Error() string { return e.message }
func (e *operationError) Unwrap() error { return e.cause }

func Run(ctx context.Context, kube client.Client, namespaces []string) error {
	return run(ctx, kube, namespaces, Identity{})
}

func run(ctx context.Context, kube client.Client, namespaces []string, identity Identity) error {
	// Legacy callers retain their original namespace preparation order. Identity
	// mode preflights both admission resources before even namespace creation.
	if identity == (Identity{}) {
		if err := controller.PrepareNamespaces(ctx, kube, append([]string{operatorNamespace}, namespaces...)); err != nil {
			return &operationError{message: "prepare bootstrap namespaces failed", cause: err}
		}
	}
	var existingSecret corev1.Secret
	secretKey := client.ObjectKey{Namespace: operatorNamespace, Name: tlsSecretName}
	err := kube.Get(ctx, secretKey, &existingSecret)
	secretExists := err == nil
	if err != nil && !apierrors.IsNotFound(err) {
		return &operationError{message: "read admission TLS Secret failed", cause: err}
	}
	if secretExists && existingSecret.Labels[managedByLabel] != managedByValue {
		return errors.New("admission TLS Secret conflicts with an unmanaged resource")
	}
	var existingWebhook admissionv1.ValidatingWebhookConfiguration
	webhookKey := client.ObjectKey{Name: webhookName}
	err = kube.Get(ctx, webhookKey, &existingWebhook)
	webhookExists := err == nil
	if err != nil && !apierrors.IsNotFound(err) {
		return &operationError{message: "read admission webhook configuration failed", cause: err}
	}
	if webhookExists && existingWebhook.Labels[managedByLabel] != managedByValue {
		return errors.New("admission webhook conflicts with an unmanaged resource")
	}
	if secretExists {
		if err := identity.validateResource(&existingSecret); err != nil {
			return err
		}
	}
	if webhookExists {
		if err := identity.validateResource(&existingWebhook); err != nil {
			return err
		}
	}
	if identity != (Identity{}) {
		if err := controller.PrepareNamespaces(ctx, kube, append([]string{operatorNamespace}, namespaces...)); err != nil {
			return &operationError{message: "prepare bootstrap namespaces failed", cause: err}
		}
	}
	if !secretExists {
		data, err := generateTLS()
		if err != nil {
			return &operationError{message: "generate admission TLS failed", cause: err}
		}
		existingSecret = corev1.Secret{ObjectMeta: metav1.ObjectMeta{
			Name: tlsSecretName, Namespace: operatorNamespace, Labels: map[string]string{managedByLabel: managedByValue},
		}, Type: corev1.SecretTypeTLS, Data: data}
		identity.apply(&existingSecret)
		if err := kube.Create(ctx, &existingSecret); apierrors.IsAlreadyExists(err) {
			existingSecret = corev1.Secret{}
			if err := kube.Get(ctx, secretKey, &existingSecret); err != nil {
				return &operationError{message: "reread admission TLS Secret failed", cause: err}
			}
		} else if err != nil {
			return &operationError{message: "create admission TLS Secret failed", cause: err}
		}
	}
	if existingSecret.Labels[managedByLabel] != managedByValue || existingSecret.DeletionTimestamp != nil {
		return errors.New("admission TLS Secret is unmanaged or terminating")
	}
	// In particular, an AlreadyExists winner must pass identity validation before
	// its material can be trusted or repaired.
	if err := identity.validateResource(&existingSecret); err != nil {
		return err
	}
	beforeSecret := existingSecret.DeepCopy()
	if !validTLS(existingSecret.Data) {
		data, err := generateTLS()
		if err != nil {
			return &operationError{message: "generate replacement admission TLS failed", cause: err}
		}
		if existingSecret.Data == nil {
			existingSecret.Data = make(map[string][]byte)
		}
		for key, value := range data {
			existingSecret.Data[key] = value
		}
	}
	identity.apply(&existingSecret)
	if !apiequality.Semantic.DeepEqual(beforeSecret, &existingSecret) {
		if err := kube.Patch(ctx, &existingSecret, client.MergeFromWithOptions(beforeSecret, client.MergeFromWithOptimisticLock{})); err != nil {
			return &operationError{message: "repair admission TLS Secret failed", cause: err}
		}
	}
	configuration := desiredWebhook(existingSecret.Data["ca.crt"])
	identity.apply(configuration)
	if !webhookExists {
		if err := kube.Create(ctx, configuration); apierrors.IsAlreadyExists(err) {
			existingWebhook = admissionv1.ValidatingWebhookConfiguration{}
			if err := kube.Get(ctx, webhookKey, &existingWebhook); err != nil {
				return &operationError{message: "reread admission webhook configuration failed", cause: err}
			}
		} else if err != nil {
			return &operationError{message: "create admission webhook configuration failed", cause: err}
		} else {
			return nil
		}
	}
	if existingWebhook.Labels[managedByLabel] != managedByValue || existingWebhook.DeletionTimestamp != nil {
		return errors.New("admission webhook configuration is unmanaged or terminating")
	}
	if err := identity.validateResource(&existingWebhook); err != nil {
		return err
	}
	beforeWebhook := existingWebhook.DeepCopy()
	if !apiequality.Semantic.DeepEqual(existingWebhook.Webhooks, configuration.Webhooks) {
		existingWebhook.Webhooks = configuration.Webhooks
	}
	identity.apply(&existingWebhook)
	if !apiequality.Semantic.DeepEqual(beforeWebhook, &existingWebhook) {
		if err := kube.Patch(ctx, &existingWebhook, client.MergeFromWithOptions(beforeWebhook, client.MergeFromWithOptimisticLock{})); err != nil {
			return &operationError{message: "repair admission webhook configuration failed", cause: err}
		}
	}
	return nil
}

func validTLS(data map[string][]byte) bool {
	pair, err := tls.X509KeyPair(data["tls.crt"], data["tls.key"])
	if err != nil || len(pair.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return false
	}
	caBlock, _ := pem.Decode(data["ca.crt"])
	if caBlock == nil {
		return false
	}
	ca, err := x509.ParseCertificate(caBlock.Bytes)
	if err != nil || !ca.IsCA || !ca.BasicConstraintsValid || ca.KeyUsage&x509.KeyUsageCertSign == 0 || ca.CheckSignatureFrom(ca) != nil {
		return false
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data["ca.crt"]) {
		return false
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "operator-webhook.paas-system.svc", KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return false
	}
	return leaf.VerifyHostname("operator-webhook.paas-system.svc.cluster.local") == nil
}

func generateTLS() (map[string][]byte, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial := func() (*big.Int, error) {
		value, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if err != nil {
			return nil, err
		}
		return value.Add(value, big.NewInt(1)), nil
	}
	caSerial, err := serial()
	if err != nil {
		return nil, err
	}
	serverSerial, err := serial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: caSerial, Subject: pkix.Name{CommonName: "paas-engine-admission-ca"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	leaf := &x509.Certificate{
		SerialNumber: serverSerial, Subject: pkix.Name{CommonName: "operator-webhook.paas-system.svc"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		DNSNames: []string{"operator-webhook.paas-system.svc", "operator-webhook.paas-system.svc.cluster.local"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &serverKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(serverKey)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"ca.crt":  pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		"tls.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		"tls.key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	}, nil
}

func desiredWebhook(caBundle []byte) *admissionv1.ValidatingWebhookConfiguration {
	port, path := int32(443), "/validate-application"
	failure, sideEffects, scope := admissionv1.Fail, admissionv1.SideEffectClassNone, admissionv1.NamespacedScope
	matchPolicy, timeout := admissionv1.Equivalent, int32(10)
	return &admissionv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: webhookName, Labels: map[string]string{managedByLabel: managedByValue}},
		Webhooks: []admissionv1.ValidatingWebhook{{
			Name: "applications.paas.mhmirzaei.ir", AdmissionReviewVersions: []string{"v1"}, FailurePolicy: &failure, SideEffects: &sideEffects,
			MatchPolicy: &matchPolicy, TimeoutSeconds: &timeout, NamespaceSelector: &metav1.LabelSelector{}, ObjectSelector: &metav1.LabelSelector{},
			ClientConfig: admissionv1.WebhookClientConfig{CABundle: caBundle, Service: &admissionv1.ServiceReference{Name: "operator-webhook", Namespace: operatorNamespace, Port: &port, Path: &path}},
			Rules:        []admissionv1.RuleWithOperations{{Operations: []admissionv1.OperationType{admissionv1.Create, admissionv1.Update}, Rule: admissionv1.Rule{APIGroups: []string{"paas.mhmirzaei.ir"}, APIVersions: []string{"v1alpha1"}, Resources: []string{"applications"}, Scope: &scope}}},
		}},
	}
}
