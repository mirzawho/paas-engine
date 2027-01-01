package integration

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

type admissionClients struct {
	admin, writer, reader, scaler, operator client.Client
	cfg                                     *rest.Config
	rest                                    rest.Interface
	stop                                    context.CancelFunc
}

func servingIdentity(t *testing.T, dir string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{webhook.ServiceDNS}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	raw, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemCert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})
	if err := os.WriteFile(filepath.Join(dir, "tls.crt"), pemCert, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0600); err != nil {
		t.Fatal(err)
	}
	return pemCert
}

func startAdmission(t *testing.T, ctx context.Context) admissionClients {
	t.Helper()
	env, cfg, kube := startAPI(t, "../../config/crd/bases")
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := rbacv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := autoscalingv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{"admission-test", systemNamespace} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	ca := servingIdentity(t, dir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	const host = "127.0.0.1"
	caPath := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caPath, []byte("invalid-ca"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := webhook.NewServer(host, port, dir); err == nil {
		t.Fatal("untrusted CA accepted")
	}
	if err := os.WriteFile(caPath, ca, 0600); err != nil {
		t.Fatal(err)
	}
	server, ready, err := webhook.NewServer(host, port, dir)
	if err != nil {
		t.Fatal(err)
	}
	if ready(nil) == nil {
		t.Fatal("ready before startup")
	}
	serverCtx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server.Start(serverCtx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(context.Context) (bool, error) { return ready(nil) == nil, nil }); err != nil {
		t.Fatal(err)
	}
	registration, err := webhook.Registration(ca)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := webhook.Registration(nil); err == nil {
		t.Fatal("empty registration trust accepted")
	}
	if len(registration.Webhooks) != 1 {
		t.Fatal("expected one admission endpoint")
	}
	hook := registration.Webhooks[0]
	if hook.ClientConfig.Service == nil || hook.ClientConfig.Service.Name != webhook.ServiceName || hook.ClientConfig.Service.Namespace != systemNamespace || hook.FailurePolicy == nil || *hook.FailurePolicy != admissionv1.Fail || hook.TimeoutSeconds == nil || *hook.TimeoutSeconds != 5 {
		t.Fatal("invalid protected webhook registration")
	}
	// envtest has no Service routing. Only substitute the endpoint, preserving
	// the real rules, CA and fail-closed policy.
	address := "https://" + host + ":" + strconv.Itoa(port) + webhook.Path
	registration.Webhooks[0].ClientConfig.Service = nil
	registration.Webhooks[0].ClientConfig.URL = &address
	hooks := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations()
	live, err := hooks.Create(ctx, registration, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Publish overlapping trust before replacing the serving pair, then
	// remove old trust only after the new endpoint is actually serving.
	next := t.TempDir()
	newCA := servingIdentity(t, next)
	overlap := append(append([]byte(nil), ca...), newCA...)
	updateTrust := func(trust []byte) {
		t.Helper()
		live.Webhooks[0].ClientConfig.CABundle = trust
		live, err = hooks.Update(ctx, live, metav1.UpdateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(caPath, trust, 0600); err != nil {
			t.Fatal(err)
		}
	}
	updateTrust(overlap)
	if err := ready(nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tls.key", "tls.crt"} {
		if err := os.Rename(filepath.Join(next, name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	// Probe the actual certificate before removing old trust.
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(newCA)
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 15*time.Second, true, func(ctx context.Context) (bool, error) {
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", net.JoinHostPort(host, strconv.Itoa(port)), &tls.Config{RootCAs: pool, ServerName: webhook.ServiceDNS, MinVersion: tls.VersionTLS12})
		if err != nil {
			return false, nil
		}
		return true, c.Close()
	}); err != nil {
		t.Fatal("serving pair did not rotate")
	}
	updateTrust(newCA)
	if err := ready(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations().Delete(context.Background(), registration.Name, metav1.DeleteOptions{}); err != nil {
			t.Error(err)
		}
	})
	newRole := func(name, ns, resource string, verbs ...string) client.Client {
		t.Helper()
		actor, err := env.AddUser(envtest.User{Name: name}, nil)
		if err != nil {
			t.Fatal(err)
		}
		role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Rules: []rbacv1.PolicyRule{{
			APIGroups: []string{api.GroupVersion.Group}, Resources: []string{resource}, Verbs: verbs,
		}}}
		if name == "operator" && ns == "admission-test" {
			verbs := []string{"get", "list", "watch", "create", "patch", "update", "delete"}
			role.Rules = append(role.Rules,
				rbacv1.PolicyRule{APIGroups: []string{api.GroupVersion.Group}, Resources: []string{"applications/status"}, Verbs: []string{"get", "patch", "update"}},
				rbacv1.PolicyRule{APIGroups: []string{"apps"}, Resources: []string{"replicasets"}, Verbs: []string{"get", "list", "watch"}},
				rbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get", "list", "watch"}},
				rbacv1.PolicyRule{APIGroups: []string{"apps"}, Resources: []string{"deployments"}, Verbs: verbs},
				rbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"services"}, Verbs: verbs},
			)
		}
		if _, err := kube.RbacV1().Roles(ns).Create(ctx, role, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		binding := &rbacv1.RoleBinding{ObjectMeta: role.ObjectMeta, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: name}, Subjects: []rbacv1.Subject{{Kind: "User", APIGroup: rbacv1.GroupName, Name: name}}}
		if _, err := kube.RbacV1().RoleBindings(ns).Create(ctx, binding, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		c, err := client.New(actor.Config(), client.Options{Scheme: scheme})
		if err != nil {
			t.Fatal(err)
		}
		// RBAC and webhook configuration caches update asynchronously. Wait for
		// the grant, then independently verify that the admission path is active.
		if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
			obj := &api.Application{}
			key := client.ObjectKey{Namespace: ns, Name: "probe"}
			var err error
			if resource == "applications/scale" {
				obj.Namespace, obj.Name = key.Namespace, key.Name
				err = c.SubResource("scale").Get(ctx, obj, &autoscalingv1.Scale{})
			} else {
				err = c.Get(ctx, key, obj)
			}
			if apierrors.IsForbidden(err) {
				return false, nil
			}
			return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
		}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	writer := newRole("writer", "admission-test", "applications", "get", "list", "watch", "create", "patch", "update", "delete")
	reader := newRole("reader", "admission-test", "applications", "get", "list", "watch")
	scaler := newRole("scaler", "admission-test", "applications/scale", "get", "patch", "update")
	operator := newRole("operator", "admission-test", "applications", "get", "list", "watch")
	probe := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: "admission-test"}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
		invalid := probe.DeepCopy()
		invalid.Spec.Resources.Requests.CPU = "99m"
		err := writer.Create(ctx, invalid, client.DryRunAll)
		if apierrors.IsInvalid(err) && strings.Contains(err.Error(), "spec.resources.requests.cpu") {
			return true, nil
		}
		return false, nil
	}); err != nil {
		t.Fatal("admission did not become active", err)
	}
	return admissionClients{admin: admin, writer: writer, reader: reader, scaler: scaler, operator: operator, cfg: cfg, rest: kube.Discovery().RESTClient(), stop: stop}
}

func checkWriterBoundaries(t *testing.T, ctx context.Context, actors admissionClients, app *api.Application) {
	t.Helper()
	denied := func(what string, err error) {
		t.Helper()
		if !apierrors.IsForbidden(err) || !strings.Contains(err.Error(), "cannot") {
			t.Fatalf("%s: expected RBAC denial, got %v", what, err)
		}
	}
	key := client.ObjectKeyFromObject(app)
	patch := client.RawPatch(types.MergePatchType, []byte(`{"spec":{"image":"nginx:changed"}}`))
	denied("reader write", actors.reader.Patch(ctx, app.DeepCopy(), patch))
	denied("reader delete", actors.reader.Delete(ctx, app.DeepCopy()))
	denied("scaler read parent", actors.scaler.Get(ctx, key, &api.Application{}))
	denied("scaler write parent", actors.scaler.Patch(ctx, app.DeepCopy(), patch))
	denied("scaler delete", actors.scaler.Delete(ctx, app.DeepCopy()))
	denied("scaler status", actors.scaler.Status().Update(ctx, app.DeepCopy()))
	denied("scaler child", actors.scaler.Patch(ctx, &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: app.Name, Namespace: app.Namespace}}, patch))
	denied("writer status", actors.writer.Status().Update(ctx, app.DeepCopy()))
	denied("writer scale", actors.writer.SubResource("scale").Get(ctx, app, &autoscalingv1.Scale{}))
	denied("operator spec", actors.operator.Patch(ctx, app.DeepCopy(), patch))
	denied("operator scale", actors.operator.SubResource("scale").Get(ctx, app, &autoscalingv1.Scale{}))
	denied("operator secret", actors.operator.Get(ctx, key, &corev1.Secret{}))
	denied("operator Pod create", actors.operator.Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: app.Namespace}}))
	denied("operator role", actors.operator.Create(ctx, &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: app.Namespace}}))
	denied("operator namespace", actors.operator.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "probe"}}))
	denied("operator ReplicaSet mutation", actors.operator.Delete(ctx, &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: app.Namespace}}))
	denied("reader cross namespace", actors.reader.Get(ctx, client.ObjectKey{Namespace: systemNamespace, Name: app.Name}, &api.Application{}))
	other := app.DeepCopy()
	other.Namespace = systemNamespace
	denied("writer cross namespace", actors.writer.Patch(ctx, other, patch))
	denied("scaler cross namespace", actors.scaler.SubResource("scale").Get(ctx, other, &autoscalingv1.Scale{}))
	if err := actors.writer.Patch(ctx, app, client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":{"example.test/app":"test"},"annotations":{"example.test/owner":"team"}}}`))); err != nil {
		t.Fatal(err)
	}
	var live api.Application
	if err := actors.reader.Get(ctx, key, &live); err != nil || live.Labels["example.test/app"] != "test" || live.Generation != app.Generation {
		t.Fatal("metadata update failed", err)
	}
	actors.stop()
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
		err := actors.writer.Patch(ctx, app.DeepCopy(), patch)
		if !apierrors.IsInternalError(err) {
			return false, nil
		}
		err = actors.scaler.SubResource("scale").Patch(ctx, app.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"spec":{"replicas":0}}`)))
		return apierrors.IsInternalError(err), nil
	}); err != nil {
		t.Fatal("unavailable endpoint did not fail closed", err)
	}
	var after api.Application
	if err := actors.reader.Get(ctx, key, &after); err != nil || live.Generation != after.Generation || !reflect.DeepEqual(live.Spec, after.Spec) {
		t.Fatal("failed admission changed Application", err)
	}
}
