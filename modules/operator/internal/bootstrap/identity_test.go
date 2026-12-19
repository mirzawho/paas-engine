package bootstrap

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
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
)

const (
	identityIDKey      = "paas.mhmirzaei.ir/installation-id"
	identitySchemaKey  = "paas.mhmirzaei.ir/package-schema"
	identityReleaseKey = "paas.mhmirzaei.ir/release-version"
)

func fixtureIdentity() Identity {
	return Identity{InstallationID: "fixture-install", PackageSchema: "1", ReleaseVersion: "operator-v1.2.3"}
}

// Check the independent TLS fixture and fake-client termination semantics even
// while the product stub prevents the race callbacks from being reached.
func TestBootstrapIdentityFixtures(t *testing.T) {
	secret, webhook := identityFixtures(t)
	assertIdentityTLS(t, secret, webhook)
	for _, object := range []client.Object{secret, webhook} {
		t.Run(reflect.TypeOf(object).Elem().Name(), func(t *testing.T) {
			assertIdentityMetadata(t, object, fixtureIdentity())
			defectIdentityObject(object, "terminating")
			kube := fake.NewClientBuilder().WithScheme(identityScheme(t)).Build()
			created := object.DeepCopyObject().(client.Object)
			if err := kube.Create(context.Background(), created); err != nil {
				t.Fatal("race fixture Create failed")
			}
			if err := kube.Delete(context.Background(), object); err != nil {
				t.Fatal("race fixture Delete failed")
			}
			after := object.DeepCopyObject().(client.Object)
			if err := kube.Get(context.Background(), client.ObjectKeyFromObject(object), after); err != nil || after.GetDeletionTimestamp() == nil {
				t.Fatal("finalizer-held race fixture did not remain terminating")
			}
		})
	}
}

// TestValidateOptionalBootstrapInstallationIdentity describes: Validate optional bootstrap installation identity
//
// IdentityFromEnvironment reads only PAAS_INSTALLATION_ID/PAAS_PACKAGE_SCHEMA/PAAS_RELEASE_VERSION using injected lookup. All absent yields zero optional identity; any present requires all3 nonempty, DNS1123 label1..63 installationID, schema1 and strict operator-vMAJOR.MINOR.PATCH. Reject partial/unsafe/unsupported values with sanitized messages that do not repeat raw input. No Kubernetes calls. Empty identity preserves original Run behavior.
func TestValidateOptionalBootstrapInstallationIdentity(t *testing.T) {
	t.Run("all absent is optional", func(t *testing.T) {
		got, err := IdentityFromEnvironment(func(key string) (string, bool) {
			switch key {
			case "PAAS_INSTALLATION_ID", "PAAS_PACKAGE_SCHEMA", "PAAS_RELEASE_VERSION":
			default:
				t.Error("lookup accessed an unrelated environment variable")
			}
			return "", false
		})
		if err != nil || got != (Identity{}) {
			t.Fatal("absent identity did not yield zero identity and success")
		}
	})
	for _, id := range []string{"a", "0", "fixture-install", strings.Repeat("a", 63)} {
		for _, version := range []string{"operator-v0.0.0", "operator-v1.2.3", "operator-v12.30.400"} {
			t.Run("valid "+id+"/"+version, func(t *testing.T) {
				want := fixtureIdentity()
				want.InstallationID, want.ReleaseVersion = id, version
				got, err := IdentityFromEnvironment(identityLookup(t, want, 7))
				if err != nil || got != want {
					t.Error("valid identity was rejected or changed")
				}
			})
		}
	}
	for mask := 1; mask < 7; mask++ {
		t.Run("partial "+string(rune('0'+mask)), func(t *testing.T) {
			_, err := IdentityFromEnvironment(identityLookup(t, fixtureIdentity(), mask))
			if err == nil {
				t.Error("partial identity accepted")
			}
		})
	}
	for _, tc := range invalidIdentityCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, err := IdentityFromEnvironment(identityLookup(t, tc.identity, 7))
			if err == nil {
				t.Error("invalid identity accepted")
			}
			assertIdentityErrorSanitized(t, err)
		})
		t.Run("direct Run validation/"+tc.name, func(t *testing.T) {
			calls := 0
			kube := fake.NewClientBuilder().WithScheme(identityScheme(t)).WithInterceptorFuncs(interceptor.Funcs{
				Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
					calls++
					return errors.New("unexpected synthetic client access")
				},
				Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
					calls++
					return errors.New("unexpected synthetic client access")
				},
			}).Build()
			err := RunWithIdentity(context.Background(), kube, []string{"demo"}, tc.identity)
			if err == nil || calls != 0 {
				t.Error("invalid direct identity was not rejected before Kubernetes access")
			}
			assertIdentityErrorSanitized(t, err)
		})
	}
}

// TestAttributeBootstrapAdmissionResourcesToInstallationIdentity describes: Attribute bootstrap admission resources to installation identity
//
// RunWithIdentity creates TLS Secret and ValidatingWebhookConfiguration with managed-by paas-engine, installation-id label, package-schema and release-version annotations. Same installation reuses valid cert/trust without replacement; release metadata update changes metadata only. Invalid TLS repair preserves identity and extra metadata/data; repeated runs idempotent. Do not require source annotation on dynamic resources because no source env exists. Legacy Run and empty identity retain old semantics.
func TestAttributeBootstrapAdmissionResourcesToInstallationIdentity(t *testing.T) {
	ctx, identity := context.Background(), fixtureIdentity()
	t.Run("create and repeat", func(t *testing.T) {
		writes := 0
		kube := identityClient(t, &writes)
		if err := RunWithIdentity(ctx, kube, []string{"demo"}, identity); err != nil {
			t.Fatal("valid identity bootstrap failed")
		}
		secret, webhook := readIdentityResources(t, kube)
		assertIdentityMetadata(t, secret, identity)
		assertIdentityMetadata(t, webhook, identity)
		assertIdentityTLS(t, secret, webhook)
		var ns corev1.Namespace
		if err := kube.Get(ctx, client.ObjectKey{Name: "demo"}, &ns); err != nil {
			t.Fatal("explicit namespace was not prepared")
		}
		writes = 0
		if err := RunWithIdentity(ctx, kube, []string{"demo"}, identity); err != nil {
			t.Fatal("repeat identity bootstrap failed")
		}
		afterSecret, afterWebhook := readIdentityResources(t, kube)
		if writes != 0 || !reflect.DeepEqual(secret, afterSecret) || !reflect.DeepEqual(webhook, afterWebhook) {
			t.Error("repeat identity bootstrap changed TLS, trust, metadata or resourceVersion")
		}
	})
	t.Run("release upgrade preserves valid near expiry TLS and extra fields", func(t *testing.T) {
		secret, webhook := identityFixtures(t)
		writes := 0
		kube := identityClient(t, &writes, secret, webhook)
		identity.ReleaseVersion = "operator-v1.2.4"
		defer func() { identity = fixtureIdentity() }()
		if err := RunWithIdentity(ctx, kube, nil, identity); err != nil {
			t.Fatal("same-install release update failed")
		}
		afterSecret, afterWebhook := readIdentityResources(t, kube)
		assertIdentityMetadata(t, afterSecret, identity)
		assertIdentityMetadata(t, afterWebhook, identity)
		assertIdentityExtras(t, afterSecret, afterWebhook)
		if !reflect.DeepEqual(secret.Data, afterSecret.Data) || !reflect.DeepEqual(webhook.Webhooks, afterWebhook.Webhooks) {
			t.Error("metadata-only release update replaced valid TLS or admission configuration")
		}
		if writes == 0 {
			t.Error("release metadata was not written")
		}
		writes = 0
		if err := RunWithIdentity(ctx, kube, nil, identity); err != nil {
			t.Fatal("repeat release update failed")
		}
		againSecret, againWebhook := readIdentityResources(t, kube)
		if writes != 0 || !reflect.DeepEqual(afterSecret, againSecret) || !reflect.DeepEqual(afterWebhook, againWebhook) {
			t.Error("release update did not converge without unnecessary writes")
		}
	})
	for _, mode := range []string{"malformed", "missing key", "expired", "wrong DNS", "unrelated CA"} {
		t.Run("same-install repair/"+mode, func(t *testing.T) {
			secret, webhook := identityFixtures(t)
			switch mode {
			case "malformed":
				secret.Data["tls.crt"] = []byte("synthetic-invalid-certificate")
			case "missing key":
				delete(secret.Data, "tls.key")
			case "expired":
				secret.Data = expiredBootstrapTLS(t)
			case "wrong DNS":
				secret.Data = syntheticBootstrapTLS(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), []string{"other.fixture.svc"})
			case "unrelated CA":
				other, _ := identityFixtures(t)
				secret.Data["ca.crt"] = other.Data["ca.crt"]
			}
			secret.Data["extra"] = []byte("synthetic-extra")
			writes := 0
			kube := identityClient(t, &writes, secret, webhook)
			if err := RunWithIdentity(ctx, kube, nil, identity); err != nil {
				t.Fatal("same-install TLS repair failed")
			}
			repaired, trust := readIdentityResources(t, kube)
			assertIdentityTLS(t, repaired, trust)
			assertIdentityMetadata(t, repaired, identity)
			assertIdentityMetadata(t, trust, identity)
			assertIdentityExtras(t, repaired, trust)
			writes = 0
			if err := RunWithIdentity(ctx, kube, nil, identity); err != nil {
				t.Fatal("repeat same-install repair failed")
			}
			again, againTrust := readIdentityResources(t, kube)
			if writes != 0 || !reflect.DeepEqual(repaired, again) || !reflect.DeepEqual(trust, againTrust) {
				t.Error("repaired identity resources are not idempotent")
			}
		})
	}
	t.Run("zero identity retains legacy semantics without adoption", func(t *testing.T) {
		secret, webhook := identityFixtures(t)
		for _, object := range []client.Object{secret, webhook} {
			delete(object.GetLabels(), identityIDKey)
			delete(object.GetAnnotations(), identitySchemaKey)
			delete(object.GetAnnotations(), identityReleaseKey)
		}
		writes := 0
		kube := identityClient(t, &writes, secret, webhook)
		before, beforeTrust := readIdentityResources(t, kube)
		if err := RunWithIdentity(ctx, kube, nil, Identity{}); err != nil {
			t.Fatal("zero identity rejected valid legacy resources or nil namespaces")
		}
		after, afterTrust := readIdentityResources(t, kube)
		if writes != 0 || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeTrust, afterTrust) {
			t.Error("zero identity changed or lifecycle-adopted legacy resources")
		}
	})
	t.Run("zero identity creates legacy resources", func(t *testing.T) {
		writes := 0
		kube := identityClient(t, &writes)
		if err := RunWithIdentity(ctx, kube, nil, Identity{}); err != nil {
			t.Fatal("zero identity did not delegate legacy bootstrap")
		}
		secret, webhook := readIdentityResources(t, kube)
		assertIdentityTLS(t, secret, webhook)
		for _, object := range []client.Object{secret, webhook} {
			if object.GetLabels()[identityIDKey] != "" || object.GetAnnotations()[identitySchemaKey] != "" || object.GetAnnotations()[identityReleaseKey] != "" {
				t.Error("zero identity claimed lifecycle ownership")
			}
		}
	})
}

// TestRefuseForeignBootstrapResourcesAndRevalidateRaces describes: Refuse foreign bootstrap resources and revalidate races
//
// Identity mode rejects foreign or missing installation-id, inconsistent schema, terminating Secret/webhook, and create-AlreadyExists race winners without verified matching identity. Preflight both existing resources before mutation where possible; never adopt or repair foreign objects even if generic managed-by label matches. Verify same-install TLS repair then trust-patch failure is recoverable on rerun with valid repaired TLS reused. No Secret values/raw errors in published diagnostics.
func TestRefuseForeignBootstrapResourcesAndRevalidateRaces(t *testing.T) {
	ctx, identity := context.Background(), fixtureIdentity()
	for _, kind := range []string{"Secret", "Webhook"} {
		for _, defect := range []string{"foreign ID", "missing ID", "missing manager", "foreign manager", "missing schema", "unsupported schema", "missing release", "invalid release", "terminating"} {
			t.Run(kind+"/"+defect+" preflight", func(t *testing.T) {
				secret, webhook := identityFixtures(t)
				// A broken companion makes premature mutation observable.
				secret.Data["tls.crt"] = []byte("synthetic-invalid-certificate")
				webhook.Webhooks[0].ClientConfig.CABundle = []byte("synthetic-stale-trust")
				var object client.Object = webhook
				if kind == "Secret" {
					object = secret
				}
				defectIdentityObject(object, defect)
				writes := 0
				kube := identityClient(t, &writes, secret, webhook)
				before, beforeTrust := readIdentityResources(t, kube)
				err := RunWithIdentity(ctx, kube, nil, identity)
				if err == nil {
					t.Error("conflicting or terminating resource accepted")
				}
				assertIdentityErrorSanitized(t, err)
				after, afterTrust := readIdentityResources(t, kube)
				if writes != 0 || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeTrust, afterTrust) {
					t.Error("preflight conflict mutated an admission resource or its companion")
				}
			})
		}
		for _, defect := range []string{"matching", "foreign ID", "missing ID", "missing manager", "unsupported schema", "missing release", "terminating"} {
			t.Run(kind+"/"+defect+" create race", func(t *testing.T) {
				secret, webhook := identityFixtures(t)
				var winner, companion client.Object = webhook, secret
				resource := schema.GroupResource{Group: admissionv1.GroupName, Resource: "validatingwebhookconfigurations"}
				if kind == "Secret" {
					winner, companion = secret, webhook
					resource = schema.GroupResource{Resource: "secrets"}
				}
				if defect != "matching" {
					defectIdentityObject(winner, defect)
					if kind == "Secret" {
						secret.Data["tls.crt"] = []byte("synthetic-invalid-certificate")
					}
				}
				raced, writesAfterRace := false, 0
				var raceSnapshot client.Object
				kube := fake.NewClientBuilder().WithScheme(identityScheme(t)).WithObjects(identityNamespaces()...).WithObjects(companion).WithInterceptorFuncs(interceptor.Funcs{
					Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
						if reflect.TypeOf(obj) == reflect.TypeOf(winner) {
							raced = true
							if err := c.Create(ctx, winner.DeepCopyObject().(client.Object)); err != nil {
								t.Fatal("race winner fixture creation failed")
							}
							// Fake Create clears deletion timestamps, just like
							// an API server. Delete with a finalizer models a
							// winner that starts terminating before the reread.
							if defect == "terminating" {
								if err := c.Delete(ctx, winner); err != nil {
									t.Fatal("race winner termination setup failed")
								}
							}
							raceSnapshot = winner.DeepCopyObject().(client.Object)
							if err := c.Get(ctx, client.ObjectKeyFromObject(winner), raceSnapshot); err != nil {
								t.Fatal("race winner snapshot unavailable")
							}
							if defect == "terminating" && raceSnapshot.GetDeletionTimestamp() == nil {
								t.Fatal("terminating race fixture did not enter deletion")
							}
							return apierrors.NewAlreadyExists(resource, winner.GetName())
						}
						return c.Create(ctx, obj, opts...)
					},
					Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
						writesAfterRace++
						return c.Patch(ctx, obj, patch, opts...)
					},
					Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
						writesAfterRace++
						return c.Update(ctx, obj, opts...)
					},
				}).Build()
				err := RunWithIdentity(ctx, kube, nil, identity)
				if !raced {
					t.Fatal("bootstrap did not reach the create race")
				}
				if defect == "matching" {
					if err != nil {
						t.Fatal("matching same-install race winner was rejected")
					}
					after, trust := readIdentityResources(t, kube)
					assertIdentityTLS(t, after, trust)
					if !reflect.DeepEqual(secret.Data, after.Data) {
						t.Error("valid same-install race winner TLS was replaced")
					}
					return
				}
				if err == nil {
					t.Error("unverified create race winner was trusted")
				}
				assertIdentityErrorSanitized(t, err)
				after := winner.DeepCopyObject().(client.Object)
				if err := kube.Get(ctx, client.ObjectKeyFromObject(winner), after); err != nil {
					t.Fatal("race winner disappeared")
				}
				if writesAfterRace != 0 || !reflect.DeepEqual(raceSnapshot, after) {
					t.Error("conflicting race winner was repaired or adopted")
				}
			})
		}
	}
	for _, kind := range []string{"Secret", "Webhook"} {
		t.Run("foreign "+kind+" prevents companion creation", func(t *testing.T) {
			secret, webhook := identityFixtures(t)
			var foreign client.Object = webhook
			var absent client.Object = secret
			if kind == "Secret" {
				foreign, absent = secret, webhook
			}
			defectIdentityObject(foreign, "foreign ID")
			writes := 0
			kube := identityClient(t, &writes, foreign)
			if err := RunWithIdentity(ctx, kube, nil, identity); err == nil {
				t.Error("foreign resource accepted with absent companion")
			}
			if writes != 0 {
				t.Error("known foreign resource did not prevent companion creation")
			}
			if err := kube.Get(ctx, client.ObjectKeyFromObject(absent), absent); !apierrors.IsNotFound(err) {
				t.Error("absent companion was created despite preflight conflict")
			}
		})
	}
	t.Run("trust patch denial recovers without replacing repaired TLS", func(t *testing.T) {
		secret, webhook := identityFixtures(t)
		secret.Data["tls.crt"] = []byte("synthetic-invalid-certificate")
		deny, attempted := true, false
		kube := fake.NewClientBuilder().WithScheme(identityScheme(t)).WithObjects(identityNamespaces()...).WithObjects(secret, webhook).WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*admissionv1.ValidatingWebhookConfiguration); ok && deny {
					attempted = true
					return apierrors.NewForbidden(schema.GroupResource{Resource: "validatingwebhookconfigurations"}, webhookName, errors.New("identity-private-fixture-marker"))
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
		err := RunWithIdentity(ctx, kube, nil, identity)
		if err == nil {
			t.Error("trust patch denial reported success")
		}
		assertIdentityErrorSanitized(t, err)
		if !attempted {
			t.Fatal("trust patch failure was not exercised")
		}
		repaired, staleTrust := readIdentityResources(t, kube)
		assertIdentityMetadata(t, repaired, identity)
		if bytes.Equal(repaired.Data["tls.crt"], secret.Data["tls.crt"]) {
			t.Fatal("test did not reach partial TLS repair")
		}
		if bytes.Equal(staleTrust.Webhooks[0].ClientConfig.CABundle, repaired.Data["ca.crt"]) {
			t.Error("denied trust patch unexpectedly persisted")
		}
		deny = false
		if err := RunWithIdentity(ctx, kube, nil, identity); err != nil {
			t.Fatal("retry after trust patch denial failed")
		}
		after, trust := readIdentityResources(t, kube)
		assertIdentityTLS(t, after, trust)
		assertIdentityExtras(t, after, trust)
		if !reflect.DeepEqual(repaired.Data, after.Data) {
			t.Error("retry rotated already repaired TLS")
		}
		if err := RunWithIdentity(ctx, kube, nil, identity); err != nil {
			t.Fatal("repeat recovered bootstrap failed")
		}
		again, againTrust := readIdentityResources(t, kube)
		if !reflect.DeepEqual(after, again) || !reflect.DeepEqual(trust, againTrust) {
			t.Error("recovery did not converge idempotently")
		}
	})
}

func identityLookup(t *testing.T, identity Identity, mask int) func(string) (string, bool) {
	t.Helper()
	return func(key string) (string, bool) {
		switch key {
		case "PAAS_INSTALLATION_ID":
			return identity.InstallationID, mask&1 != 0
		case "PAAS_PACKAGE_SCHEMA":
			return identity.PackageSchema, mask&2 != 0
		case "PAAS_RELEASE_VERSION":
			return identity.ReleaseVersion, mask&4 != 0
		default:
			t.Error("identity lookup read an unrelated environment variable")
			return "", false
		}
	}
}

func invalidIdentityCases() []struct {
	name     string
	identity Identity
} {
	var cases []struct {
		name     string
		identity Identity
	}
	for field, values := range map[string][]string{
		"id":      {"", "Upper", "-start", "end-", "dot.name", "under_score", "two words", "../escape", strings.Repeat("a", 64), "identity-private-fixture-marker\n"},
		"schema":  {"", "0", "2", "01", " 1", "identity-private-fixture-marker"},
		"release": {"", "v1.2.3", "1.2.3", "operator-v1.2", "operator-v01.2.3", "operator-v1.02.3", "operator-v1.2.03", "operator-v1.2.3-rc.1", "operator-v1.2.3+build", "operator-v1.2.3\n", "identity-private-fixture-marker"},
	} {
		for i, value := range values {
			identity := fixtureIdentity()
			switch field {
			case "id":
				identity.InstallationID = value
			case "schema":
				identity.PackageSchema = value
			case "release":
				identity.ReleaseVersion = value
			}
			cases = append(cases, struct {
				name     string
				identity Identity
			}{field + "/" + string(rune('a'+i)), identity})
		}
	}
	return cases
}

func assertIdentityErrorSanitized(t *testing.T, err error) {
	t.Helper()
	if err != nil && (strings.Contains(err.Error(), "identity-private-fixture-marker") || strings.Contains(err.Error(), "BEGIN ") || strings.ContainsAny(err.Error(), "\r\n")) {
		t.Error("identity failure disclosed raw fixture content or multiline input")
	}
}

func identityScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal("register core fixture APIs failed")
	}
	if err := admissionv1.AddToScheme(scheme); err != nil {
		t.Fatal("register admission fixture APIs failed")
	}
	return scheme
}

func identityNamespaces() []client.Object {
	return []client.Object{
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: operatorNamespace}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "demo"}},
	}
}

func identityClient(t *testing.T, writes *int, objects ...client.Object) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(identityScheme(t)).WithObjects(identityNamespaces()...).WithObjects(objects...).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			*writes++
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			*writes++
			return c.Update(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			*writes++
			return c.Patch(ctx, obj, patch, opts...)
		},
	}).Build()
}

func identityFixtures(t *testing.T) (*corev1.Secret, *admissionv1.ValidatingWebhookConfiguration) {
	t.Helper()
	data := syntheticBootstrapTLS(t, time.Now().Add(-time.Hour), time.Now().Add(30*time.Minute), []string{"operator-webhook.paas-system.svc", "operator-webhook.paas-system.svc.cluster.local"})
	data["extra"] = []byte("synthetic-extra")
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: tlsSecretName, Namespace: operatorNamespace}, Type: corev1.SecretTypeTLS, Data: data}
	webhook := desiredWebhook(data["ca.crt"])
	for _, object := range []client.Object{secret, webhook} {
		object.SetLabels(map[string]string{managedByLabel: managedByValue, identityIDKey: fixtureIdentity().InstallationID, "example.test/extra": "keep"})
		object.SetAnnotations(map[string]string{identitySchemaKey: "1", identityReleaseKey: fixtureIdentity().ReleaseVersion, "example.test/extra": "keep"})
	}
	return secret, webhook
}

func readIdentityResources(t *testing.T, kube client.Client) (*corev1.Secret, *admissionv1.ValidatingWebhookConfiguration) {
	t.Helper()
	secret, webhook := &corev1.Secret{}, &admissionv1.ValidatingWebhookConfiguration{}
	if err := kube.Get(context.Background(), client.ObjectKey{Namespace: operatorNamespace, Name: tlsSecretName}, secret); err != nil {
		t.Fatal("TLS Secret fixture unavailable")
	}
	if err := kube.Get(context.Background(), client.ObjectKey{Name: webhookName}, webhook); err != nil {
		t.Fatal("webhook fixture unavailable")
	}
	return secret, webhook
}

func assertIdentityMetadata(t *testing.T, object client.Object, identity Identity) {
	t.Helper()
	if object.GetLabels()[managedByLabel] != managedByValue || object.GetLabels()[identityIDKey] != identity.InstallationID || object.GetAnnotations()[identitySchemaKey] != identity.PackageSchema || object.GetAnnotations()[identityReleaseKey] != identity.ReleaseVersion {
		t.Error("admission resource lacks the expected lifecycle identity metadata")
	}
}

func assertIdentityExtras(t *testing.T, secret *corev1.Secret, webhook *admissionv1.ValidatingWebhookConfiguration) {
	t.Helper()
	for _, object := range []client.Object{secret, webhook} {
		if object.GetLabels()["example.test/extra"] != "keep" || object.GetAnnotations()["example.test/extra"] != "keep" {
			t.Error("identity reconciliation lost unrelated metadata")
		}
	}
	if !bytes.Equal(secret.Data["extra"], []byte("synthetic-extra")) {
		t.Error("identity reconciliation lost unrelated Secret data")
	}
}

func assertIdentityTLS(t *testing.T, secret *corev1.Secret, webhook *admissionv1.ValidatingWebhookConfiguration) {
	t.Helper()
	if secret.Type != corev1.SecretTypeTLS {
		t.Error("admission Secret is not a TLS Secret")
	}
	pair, err := tls.X509KeyPair(secret.Data["tls.crt"], secret.Data["tls.key"])
	if err != nil || len(pair.Certificate) == 0 {
		t.Fatal("admission TLS is not a matching certificate/key pair")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal("admission certificate is not parseable")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(secret.Data["ca.crt"]) {
		t.Fatal("admission CA trust is not parseable")
	}
	for _, dns := range []string{"operator-webhook.paas-system.svc", "operator-webhook.paas-system.svc.cluster.local"} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: dns, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
			t.Error("admission TLS is not valid for its Service DNS identity")
		}
	}
	if len(webhook.Webhooks) != 1 || !bytes.Equal(webhook.Webhooks[0].ClientConfig.CABundle, secret.Data["ca.crt"]) {
		t.Error("webhook does not trust the prepared admission CA")
	}
}

func defectIdentityObject(object client.Object, defect string) {
	switch defect {
	case "foreign ID":
		object.GetLabels()[identityIDKey] = "other-install"
	case "missing ID":
		delete(object.GetLabels(), identityIDKey)
	case "missing manager":
		delete(object.GetLabels(), managedByLabel)
	case "foreign manager":
		object.GetLabels()[managedByLabel] = "other-manager"
	case "missing schema":
		delete(object.GetAnnotations(), identitySchemaKey)
	case "unsupported schema":
		object.GetAnnotations()[identitySchemaKey] = "2"
	case "missing release":
		delete(object.GetAnnotations(), identityReleaseKey)
	case "invalid release":
		object.GetAnnotations()[identityReleaseKey] = "identity-private-fixture-marker"
	case "terminating":
		now := metav1.Now()
		object.SetDeletionTimestamp(&now)
		object.SetFinalizers([]string{"example.test/hold"})
	}
}
