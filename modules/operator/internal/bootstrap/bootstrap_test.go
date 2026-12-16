package bootstrap

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/yaml"
)

// TestPrepareAdmissionTLSAndExplicitNamespacesSafely verifies bootstrap's own
// resource boundary using only synthetic objects and in-memory test keys.
func TestPrepareAdmissionTLSAndExplicitNamespacesSafely(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := admissionv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	const namespace = "paas-system"
	const secretName = "operator-webhook-tls"
	const webhookName = "operator-validating-webhook"
	const managedBy = "app.kubernetes.io/managed-by"
	secretKey := client.ObjectKey{Namespace: namespace, Name: secretName}
	webhookKey := client.ObjectKey{Name: webhookName}
	manifest, err := os.ReadFile("../../config/webhook/validating-webhook.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var expected admissionv1.ValidatingWebhookConfiguration
	if err := yaml.Unmarshal(manifest, &expected); err != nil {
		t.Fatal(err)
	}
	read := func(t *testing.T, kube client.Client) (*corev1.Secret, *admissionv1.ValidatingWebhookConfiguration) {
		t.Helper()
		secret := &corev1.Secret{}
		webhook := &admissionv1.ValidatingWebhookConfiguration{}
		if err := kube.Get(ctx, secretKey, secret); err != nil {
			t.Fatalf("TLS Secret was not prepared (%T)", err)
		}
		if err := kube.Get(ctx, webhookKey, webhook); err != nil {
			t.Fatalf("validating webhook was not prepared (%T)", err)
		}
		return secret, webhook
	}
	verify := func(t *testing.T, secret *corev1.Secret, webhook *admissionv1.ValidatingWebhookConfiguration) {
		t.Helper()
		if secret.Labels[managedBy] != "paas-engine" || webhook.Labels[managedBy] != "paas-engine" {
			t.Error("bootstrap resources lack the explicit managed ownership marker")
		}
		pair, err := tls.X509KeyPair(secret.Data["tls.crt"], secret.Data["tls.key"])
		if err != nil || len(pair.Certificate) == 0 {
			t.Fatal("bootstrap did not prepare a valid matching server certificate/key")
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			t.Fatal("server certificate cannot be parsed")
		}
		caBlock, _ := pem.Decode(secret.Data["ca.crt"])
		if caBlock == nil {
			t.Fatal("CA certificate is not PEM")
		}
		ca, err := x509.ParseCertificate(caBlock.Bytes)
		if err != nil {
			t.Fatal("CA certificate cannot be parsed")
		}
		if !ca.IsCA || !ca.BasicConstraintsValid || ca.KeyUsage&x509.KeyUsageCertSign == 0 || ca.CheckSignatureFrom(ca) != nil {
			t.Error("bootstrap trust root is not a valid self-signed CA")
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(secret.Data["ca.crt"]) {
			t.Fatal("CA trust bundle cannot be loaded")
		}
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "operator-webhook.paas-system.svc", KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
			t.Error("server certificate is not currently trusted for the webhook Service DNS name")
		}
		if err := leaf.VerifyHostname("operator-webhook.paas-system.svc.cluster.local"); err != nil {
			t.Error("server certificate lacks the fully qualified Service DNS identity")
		}
		if len(webhook.Webhooks) != len(expected.Webhooks) {
			t.Fatalf("got %d webhooks; want %d", len(webhook.Webhooks), len(expected.Webhooks))
		}
		for i, want := range expected.Webhooks {
			got := webhook.Webhooks[i]
			if got.Name != want.Name || !reflect.DeepEqual(got.Rules, want.Rules) || !reflect.DeepEqual(got.ClientConfig.Service, want.ClientConfig.Service) || !reflect.DeepEqual(got.AdmissionReviewVersions, want.AdmissionReviewVersions) || !reflect.DeepEqual(got.FailurePolicy, want.FailurePolicy) || !reflect.DeepEqual(got.SideEffects, want.SideEffects) {
				t.Error("prepared webhook differs from the fail-closed product manifest")
			}
			if got.ClientConfig.URL != nil || !bytes.Equal(got.ClientConfig.CABundle, secret.Data["ca.crt"]) {
				t.Error("webhook trust is not coordinated with the Service TLS Secret")
			}
		}
	}
	existing := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "bootstrap-existing", Labels: map[string]string{"example.test/owner": "independent"}, Annotations: map[string]string{"example.test/note": "preserve"}, OwnerReferences: []metav1.OwnerReference{{APIVersion: "example.test/v1", Kind: "Team", Name: "independent", UID: "team-synthetic-uid"}}}}
	writes := 0
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			writes++
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			writes++
			return c.Update(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			writes++
			return c.Patch(ctx, obj, patch, opts...)
		},
	}).Build()
	var originalNamespace corev1.Namespace
	if err := kube.Get(ctx, client.ObjectKeyFromObject(existing), &originalNamespace); err != nil {
		t.Fatal(err)
	}
	targets := []string{"bootstrap-existing", "bootstrap-created"}
	if err := Run(ctx, kube, targets); err != nil {
		t.Fatalf("valid bootstrap failed (%T)", err)
	}
	secret, webhook := read(t, kube)
	verify(t, secret, webhook)
	for _, name := range []string{namespace, "bootstrap-created"} {
		var ns corev1.Namespace
		if err := kube.Get(ctx, client.ObjectKey{Name: name}, &ns); err != nil {
			t.Fatalf("required namespace was not prepared (%T)", err)
		}
		if len(ns.OwnerReferences) != 0 {
			t.Error("created namespace has a dependent owner")
		}
	}
	var afterNamespace corev1.Namespace
	if err := kube.Get(ctx, client.ObjectKeyFromObject(existing), &afterNamespace); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&originalNamespace, &afterNamespace) {
		t.Error("bootstrap adopted or changed existing namespace metadata")
	}
	t.Run("repeat bootstrap makes no writes", func(t *testing.T) {
		writes = 0
		if err := Run(ctx, kube, targets); err != nil {
			t.Fatalf("repeat bootstrap failed (%T)", err)
		}
		afterSecret, afterWebhook := read(t, kube)
		if writes != 0 || !reflect.DeepEqual(secret, afterSecret) || !reflect.DeepEqual(webhook, afterWebhook) {
			t.Error("repeat bootstrap rewrote TLS data, trust or resourceVersion")
		}
	})
	for _, kind := range []string{"Secret", "ValidatingWebhookConfiguration"} {
		t.Run("foreign "+kind+" remains untouched", func(t *testing.T) {
			var foreign client.Object
			if kind == "Secret" {
				foreign = secret.DeepCopy()
			} else {
				foreign = webhook.DeepCopy()
			}
			foreign.SetLabels(nil)
			var companion client.Object = secret.DeepCopy()
			if kind == "Secret" {
				companion = webhook.DeepCopy()
			}
			own := fake.NewClientBuilder().WithScheme(scheme).WithObjects(foreign, companion).Build()
			companionBefore := companion.DeepCopyObject().(client.Object)
			if err := own.Get(ctx, client.ObjectKeyFromObject(companion), companionBefore); err != nil {
				t.Fatal(err)
			}
			before := foreign.DeepCopyObject().(client.Object)
			if err := own.Get(ctx, client.ObjectKeyFromObject(foreign), before); err != nil {
				t.Fatal(err)
			}
			if err := Run(ctx, own, []string{"bootstrap-created"}); err == nil {
				t.Error("foreign same-name bootstrap resource accepted")
			}
			after := foreign.DeepCopyObject().(client.Object)
			if err := own.Get(ctx, client.ObjectKeyFromObject(foreign), after); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Error("foreign bootstrap resource changed or adopted")
			}
			if err := own.Get(ctx, client.ObjectKeyFromObject(companion), companion); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(companionBefore, companion) {
				t.Error("valid managed companion changed while a foreign resource conflicted")
			}
		})
	}
	for _, mode := range []string{"malformed", "expired", "missing key", "missing CA", "mismatched key", "unrelated CA", "wrong Service DNS"} {
		t.Run("owned "+mode+" TLS repaired with coordinated trust", func(t *testing.T) {
			broken := secret.DeepCopy()
			trust := webhook.DeepCopy()
			switch mode {
			case "malformed":
				broken.Data["tls.crt"] = []byte("synthetic-malformed-certificate")
			case "expired":
				broken.Data = expiredBootstrapTLS(t)
			case "missing key":
				delete(broken.Data, "tls.key")
			case "missing CA":
				delete(broken.Data, "ca.crt")
			case "mismatched key", "unrelated CA":
				other, err := generateTLS()
				if err != nil {
					t.Fatal("synthetic replacement material setup failed")
				}
				key := "tls.key"
				if mode == "unrelated CA" {
					key = "ca.crt"
				}
				broken.Data[key] = other[key]
			case "wrong Service DNS":
				broken.Data = syntheticBootstrapTLS(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), []string{"other.paas-system.svc"})
			}
			own := fake.NewClientBuilder().WithScheme(scheme).WithObjects(broken, trust).Build()
			if err := Run(ctx, own, []string{"bootstrap-created"}); err != nil {
				t.Fatalf("owned TLS repair failed (%T)", err)
			}
			repaired, repairedTrust := read(t, own)
			verify(t, repaired, repairedTrust)
			if bytes.Equal(repaired.Data["tls.crt"], broken.Data["tls.crt"]) {
				t.Error("invalid owned serving certificate was not replaced")
			}
			if err := Run(ctx, own, []string{"bootstrap-created"}); err != nil {
				t.Fatal("repeat repaired bootstrap failed")
			}
			again, againTrust := read(t, own)
			if !reflect.DeepEqual(repaired, again) || !reflect.DeepEqual(repairedTrust, againTrust) {
				t.Error("repeat repair changed already valid material or trust")
			}
		})
	}
	t.Run("valid near-expiry material is reused without proactive renewal", func(t *testing.T) {
		near := secret.DeepCopy()
		near.Data = syntheticBootstrapTLS(t, time.Now().Add(-time.Hour), time.Now().Add(30*time.Minute), []string{"operator-webhook.paas-system.svc", "operator-webhook.paas-system.svc.cluster.local"})
		trust := desiredWebhook(near.Data["ca.crt"])
		own := fake.NewClientBuilder().WithScheme(scheme).WithObjects(near, trust).Build()
		before, beforeTrust := read(t, own)
		if err := Run(ctx, own, nil); err != nil {
			t.Fatal("valid near-expiry bootstrap failed")
		}
		after, afterTrust := read(t, own)
		verify(t, after, afterTrust)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeTrust, afterTrust) {
			t.Error("valid near-expiry material was proactively renewed")
		}
	})
	t.Run("trust patch denial returns error and retry converges", func(t *testing.T) {
		broken := secret.DeepCopy()
		broken.Data["tls.crt"] = []byte("synthetic-malformed")
		deny, attempted := true, false
		own := fake.NewClientBuilder().WithScheme(scheme).WithObjects(broken, webhook.DeepCopy()).WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, c client.WithWatch, object client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := object.(*admissionv1.ValidatingWebhookConfiguration); ok && deny {
					attempted = true
					return apierrors.NewForbidden(schema.GroupResource{Resource: "validatingwebhookconfigurations"}, webhookName, errors.New("private-trust-marker"))
				}
				return c.Patch(ctx, object, patch, opts...)
			},
		}).Build()
		if err := Run(ctx, own, nil); err == nil || strings.Contains(err.Error(), "private-trust-marker") {
			t.Error("denied trust repair reported success or disclosed its raw error")
		}
		if !attempted {
			t.Fatal("test did not exercise the trust patch failure")
		}
		// This strategy is not atomic: managed TLS may already have been repaired.
		// Retry must converge from that actual partial state, not require rollback.
		deny = false
		if err := Run(ctx, own, nil); err != nil {
			t.Fatal("retry after trust denial failed")
		}
		repaired, trust := read(t, own)
		verify(t, repaired, trust)
		if err := Run(ctx, own, nil); err != nil {
			t.Fatal("repeat after trust recovery failed")
		}
		again, againTrust := read(t, own)
		if !reflect.DeepEqual(repaired, again) || !reflect.DeepEqual(trust, againTrust) {
			t.Error("converged trust retry was not idempotent")
		}
	})
	t.Run("permission failure is safe and not success", func(t *testing.T) {
		own := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, ok := obj.(*corev1.Secret); ok {
					return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, secretName, errors.New("private-permission-marker"))
				}
				return c.Create(ctx, obj, opts...)
			},
		}).Build()
		err := Run(ctx, own, []string{"bootstrap-created"})
		if err == nil {
			t.Fatal("denied TLS preparation reported success")
		}
		if strings.Contains(err.Error(), "private-permission-marker") || strings.Contains(err.Error(), "BEGIN") {
			t.Error("bootstrap error disclosed private error content or key material")
		}
	})
	t.Run("terminating namespace rejected", func(t *testing.T) {
		terminating := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}, Status: corev1.NamespaceStatus{Phase: corev1.NamespaceTerminating}}
		own := fake.NewClientBuilder().WithScheme(scheme).WithObjects(terminating).Build()
		if err := Run(ctx, own, []string{"bootstrap-created"}); err == nil {
			t.Error("terminating system namespace accepted")
		}
	})
}

func expiredBootstrapTLS(t *testing.T) map[string][]byte {
	t.Helper()
	return syntheticBootstrapTLS(t, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour), []string{"operator-webhook.paas-system.svc"})
}

func syntheticBootstrapTLS(t *testing.T, before, after time.Time, dnsNames []string) map[string][]byte {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal("synthetic CA key generation failed")
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal("synthetic server key generation failed")
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: before, NotAfter: after, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal("synthetic expired CA generation failed")
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: before, NotAfter: after, DNSNames: dnsNames, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &serverKey.PublicKey, caKey)
	if err != nil {
		t.Fatal("synthetic expired server certificate generation failed")
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(serverKey)
	if err != nil {
		t.Fatal("synthetic key encoding failed")
	}
	return map[string][]byte{"ca.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), "tls.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), "tls.key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})}
}
