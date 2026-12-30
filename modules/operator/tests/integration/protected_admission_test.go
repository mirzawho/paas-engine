package integration

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

type admissionClients struct {
	admin, provisioner, writer, manager, wrongRole, operator client.Client
	stop                                                     context.CancelFunc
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
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{"admission-test", api.SystemNamespace} {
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
	if _, _, err := webhook.NewServer(host, port, dir, admin); err == nil {
		t.Fatal("untrusted CA accepted")
	}
	if err := os.WriteFile(caPath, ca, 0600); err != nil {
		t.Fatal(err)
	}
	server, ready, err := webhook.NewServer(host, port, dir, admin)
	if err != nil {
		t.Fatal(err)
	}
	if ready(nil) == nil {
		t.Fatal("ready before startup")
	}
	serverCtx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server.Start(serverCtx) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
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
	if hook.ClientConfig.Service == nil || hook.ClientConfig.Service.Name != webhook.ServiceName || hook.ClientConfig.Service.Namespace != api.SystemNamespace || hook.FailurePolicy == nil || *hook.FailurePolicy != admissionv1.Fail || hook.TimeoutSeconds == nil || *hook.TimeoutSeconds != 5 {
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
	newRole := func(name, group, ns, resource string, verbs ...string) client.Client {
		t.Helper()
		actor, err := env.AddUser(envtest.User{Name: name, Groups: []string{group}}, nil)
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
			var obj client.Object = &api.Application{}
			if resource == "applicationcontrols" {
				obj = &api.ApplicationControl{}
			}
			err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: "probe"}, obj)
			if apierrors.IsForbidden(err) {
				return false, nil
			}
			return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
		}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	provisioner := newRole("provisioner", webhook.Provisioners, "admission-test", "applications", "get", "create", "delete")
	newRole("provisioner", webhook.Provisioners, api.SystemNamespace, "applicationcontrols", "get", "create")
	writer := newRole("writer", webhook.Writers, "admission-test", "applications", "get", "update", "patch", "create")
	manager := newRole("manager", webhook.Managers, api.SystemNamespace, "applicationcontrols", "get", "patch")
	// Exercise admission separately from ordinary RBAC denial. This identity
	// can patch controls through RBAC but is not in the management group.
	wrongRole := newRole("wrong-role", webhook.Writers, api.SystemNamespace, "applicationcontrols", "get", "patch")
	operator := newRole("operator", "paas-engine:operator", api.SystemNamespace, "applicationcontrols", "get", "delete")
	newRole("operator", "paas-engine:operator", "admission-test", "applications", "get")
	// An ordinary user with create permission must still be rejected by admission.
	probe := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: "admission-test"}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
		err := writer.Create(ctx, probe.DeepCopy(), client.DryRunAll)
		if apierrors.IsForbidden(err) && strings.Contains(err.Error(), "writer role required") {
			return true, nil
		}
		if apierrors.IsInternalError(err) {
			return false, nil
		}
		return false, err
	}); err != nil {
		t.Fatal(err)
	}
	return admissionClients{admin, provisioner, writer, manager, wrongRole, operator, stop}
}

func checkWriterBoundaries(t *testing.T, ctx context.Context, actors admissionClients, app *api.Application) {
	t.Helper()
	denied := func(what string, err error) {
		t.Helper()
		if !apierrors.IsForbidden(err) {
			t.Fatalf("%s: expected denial, got %v", what, err)
		}
	}
	denied("delete", actors.writer.Delete(ctx, app.DeepCopy()))
	denied("status", actors.writer.Status().Update(ctx, app.DeepCopy()))
	denied("application metadata", actors.writer.Patch(ctx, app.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":{"protected":"changed"}}}`))))
	ref := api.ApplicationReference{Namespace: app.Namespace, Name: app.Name, UID: app.UID}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
	denied("control creation", actors.writer.Create(ctx, control.DeepCopy()))
	for _, meta := range []func(*api.ApplicationControl){
		func(c *api.ApplicationControl) { c.Finalizers = []string{"example.test/protected"} },
		func(c *api.ApplicationControl) { c.Labels = map[string]string{"protected": "true"} },
		func(c *api.ApplicationControl) { c.Annotations = map[string]string{"protected": "true"} },
	} {
		bad := control.DeepCopy()
		meta(bad)
		denied("control creation with user metadata", actors.provisioner.Create(ctx, bad))
	}
	wrong := control.DeepCopy()
	wrong.Spec.ApplicationRef.UID = "old-uid"
	wrong.Name = api.ControlName(wrong.Spec.ApplicationRef.UID)
	denied("stale uid", actors.provisioner.Create(ctx, wrong))
	wrong = control.DeepCopy()
	wrong.Name = "wrong-name"
	denied("noncanonical name", actors.provisioner.Create(ctx, wrong))
	if err := actors.provisioner.Create(ctx, control); err != nil {
		t.Fatal(err)
	}
	patch := func(c client.Client, body string) error {
		return c.Patch(ctx, control.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(body)))
	}
	if err := patch(actors.wrongRole, `{"spec":{"intent":"running"}}`); !apierrors.IsForbidden(err) || !strings.Contains(err.Error(), "writer role required") {
		t.Fatalf("role admission was bypassed: %v", err)
	}
	denied("writer intent", patch(actors.writer, `{"spec":{"intent":"running"}}`))
	denied("control metadata", patch(actors.manager, `{"metadata":{"annotations":{"protected":"changed"}}}`))
	if err := patch(actors.manager, `{"spec":{"applicationRef":{"name":"changed"}}}`); !apierrors.IsInvalid(err) {
		t.Fatalf("binding update: %v", err)
	}
	var stored api.ApplicationControl
	if err := actors.manager.Get(ctx, client.ObjectKeyFromObject(control), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Generation != control.Generation || stored.Spec != control.Spec || len(stored.Annotations) != 0 {
		t.Fatal("rejected update mutated control")
	}
	if err := actors.manager.Patch(ctx, control.DeepCopy(), client.RawPatch(types.JSONPatchType, []byte(`[{"op":"test","path":"/metadata/uid","value":"stale"},{"op":"replace","path":"/spec/intent","value":"running"}]`))); err == nil {
		t.Fatal("stale precondition accepted")
	}
	cmd := fmt.Sprintf(`[{"op":"test","path":"/metadata/uid","value":%q},{"op":"test","path":"/metadata/resourceVersion","value":%q},{"op":"replace","path":"/spec/intent","value":"running"}]`, control.UID, control.ResourceVersion)
	if err := actors.manager.Patch(ctx, control.DeepCopy(), client.RawPatch(types.JSONPatchType, []byte(cmd))); err != nil {
		t.Fatal(err)
	}
	if err := actors.manager.Get(ctx, client.ObjectKeyFromObject(control), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Spec.Intent != api.IntentRunning || stored.Generation != control.Generation+1 {
		t.Fatal("intent update did not persist")
	}
	if err := actors.provisioner.Delete(ctx, app.DeepCopy()); err != nil {
		t.Fatal(err)
	}
	denied("control for deleted application", patch(actors.manager, `{"spec":{"intent":"stopped"}}`))
	replacement := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: app.Name, Namespace: app.Namespace}, Spec: app.Spec}
	if err := actors.provisioner.Create(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	if replacement.UID == app.UID {
		t.Fatal("expected new instance")
	}
	denied("control for replaced application", patch(actors.manager, `{"spec":{"intent":"stopped"}}`))
	fresh := &api.ApplicationControl{
		ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(replacement.UID), Namespace: api.SystemNamespace},
		Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{
			Namespace: replacement.Namespace, Name: replacement.Name, UID: replacement.UID,
		}, Intent: api.IntentStopped},
	}
	if err := actors.provisioner.Create(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if fresh.Name == control.Name || fresh.UID == control.UID || fresh.Spec.ApplicationRef.UID != replacement.UID {
		t.Fatal("replacement reused a previous control binding")
	}
	actors.stop()
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
		err := patch(actors.manager, `{"spec":{"intent":"stopped"}}`)
		return apierrors.IsInternalError(err), nil
	}); err != nil {
		t.Fatal("unavailable endpoint did not fail closed")
	}

	var after api.ApplicationControl
	if err := actors.manager.Get(ctx, client.ObjectKeyFromObject(control), &after); err != nil {
		t.Fatal(err)
	}
	if after.Generation != stored.Generation || after.Spec != stored.Spec {
		t.Fatal("failed admission changed control")
	}
}
