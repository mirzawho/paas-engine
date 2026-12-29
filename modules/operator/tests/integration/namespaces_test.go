package integration

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	operatormanager "github.com/mirzawho/paas-engine/modules/operator/internal/manager"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestNamespaces(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	for _, ns := range []string{api.SystemNamespace, "team-a"} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	ca := servingIdentity(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	reads := map[string]int{}
	var appWatch io.ReadCloser
	watchCount := 0
	var failNext atomic.Bool
	var failedReads atomic.Int32
	var namespaceWrites atomic.Int32
	observed := rest.CopyConfig(cfg)
	observed.Wrap(func(base http.RoundTripper) http.RoundTripper {
		return managerTransport(func(req *http.Request) (*http.Response, error) {
			if (req.URL.Path == "/api/v1/namespaces" || strings.HasPrefix(req.URL.Path, "/api/v1/namespaces/") && strings.Count(req.URL.Path, "/") == 4) && req.Method != http.MethodGet {
				namespaceWrites.Add(1)
			}
			if req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/applications/") {
				mu.Lock()
				reads[req.URL.Path]++
				mu.Unlock()
			}
			if req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/namespaces/team-a/applications/web") && failNext.CompareAndSwap(true, false) {
				failedReads.Add(1)
				return nil, errors.New("synthetic application read failure")
			}
			resp, err := base.RoundTrip(req)
			if err == nil && req.URL.Query().Get("watch") == "true" && strings.HasSuffix(req.URL.Path, "/applications") {
				mu.Lock()
				appWatch = resp.Body
				watchCount++
				mu.Unlock()
			}
			return resp, err
		})
	})
	o := config.Options{HealthAddress: net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t))), AdmissionHost: "127.0.0.1", AdmissionPort: freePort(t), CertDir: dir, LeaderElection: true, LeaderElectionID: "test-namespaces", LeaderElectionNamespace: api.SystemNamespace, ShutdownTimeout: 5 * time.Second}
	mgr, err := operatormanager.New(observed, o)
	if err != nil {
		t.Fatal(err)
	}
	makeApp := func(ns, name string) *api.Application {
		return &api.Application{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	}
	a := makeApp("team-a", "web")
	for _, app := range []*api.Application{a, makeApp("team-a", "worker"), makeApp(api.SystemNamespace, "web")} {
		if err := mgr.GetClient().Create(ctx, app); err != nil {
			t.Fatal(err)
		}
	}
	stopped := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(a.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: a.Namespace, Name: a.Name, UID: a.UID}, Intent: api.IntentStopped}}
	if err := mgr.GetClient().Create(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	mctx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- mgr.Start(mctx) }()
	t.Cleanup(func() {
		stop()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("manager did not stop")
		}
	})
	poll := func(f func() bool) {
		t.Helper()
		if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 25*time.Second, true, func(context.Context) (bool, error) { return f(), nil }); err != nil {
			t.Fatal(err)
		}
	}
	// envtest has no Service routing. Create fixture objects while admission is
	// unregistered, then restore the exact protected registration.
	hooks := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations()
	reg, err := webhook.Registration(ca)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	count := func(ns, name string) int {
		mu.Lock()
		defer mu.Unlock()
		return reads["/apis/"+api.GroupVersion.String()+"/namespaces/"+ns+"/applications/"+name]
	}
	poll(func() bool {
		return count("team-a", "web") > 0 && count("team-a", "worker") > 0 && count(api.SystemNamespace, "web") > 0
	})
	// Simulate a broken Application watch and wait for the same manager to reconnect.
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return appWatch != nil })
	mu.Lock()
	oldWatch, beforeWatch := appWatch, watchCount
	mu.Unlock()
	if err := oldWatch.Close(); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return watchCount > beforeWatch })
	if err = hooks.Delete(ctx, reg.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	beforeEdit := count("team-a", "web")
	failNext.Store(true)
	a.Spec.Image = "nginx:edited"
	if err := mgr.GetClient().Update(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err = kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-b"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	b := makeApp("team-b", "web")
	if err = mgr.GetClient().Create(ctx, b); err != nil {
		t.Fatal(err)
	}
	if b.UID == a.UID || b.UID == "" {
		t.Fatal("same-name Applications did not have distinct UIDs")
	}
	missing := makeApp("not-provisioned", "web")
	if err = mgr.GetClient().Create(ctx, missing); err == nil {
		t.Fatal("created application in missing namespace")
	}
	if _, err = hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool {
		return count("team-b", "web") > 0 && failedReads.Load() == 1 && count("team-a", "web") > beforeEdit+1
	})
	var control api.ApplicationControl
	if err := mgr.GetAPIReader().Get(ctx, client.ObjectKeyFromObject(stopped), &control); err != nil || control.Spec.Intent != api.IntentStopped {
		t.Fatalf("stop changed after edit: %v", err)
	}
	var got api.Application
	if err = mgr.GetAPIReader().Get(ctx, client.ObjectKeyFromObject(b), &got); err != nil || got.UID != b.UID {
		t.Fatalf("wrong application: %v", err)
	}
	for _, ns := range []string{"team-a", "team-b", api.SystemNamespace} {
		var pods corev1.PodList
		if err := mgr.GetAPIReader().List(ctx, &pods, client.InNamespace(ns)); err != nil || len(pods.Items) != 0 {
			t.Fatalf("unexpected pods in %s: %v", ns, err)
		}
	}
	// A control deletion must schedule the same live instance. Administrative
	// fixture writes stay separate from the manager's read-only behavior.
	beforeDelete := count("team-a", "web")
	if err := mgr.GetClient().Delete(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return count("team-a", "web") > beforeDelete })
	if err := hooks.Delete(ctx, reg.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.GetClient().Delete(ctx, a); err != nil {
		t.Fatal(err)
	}
	replacement := makeApp(a.Namespace, a.Name)
	if err := mgr.GetClient().Create(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	if replacement.UID == a.UID {
		t.Fatal("replacement reused the old UID")
	}
	// Deliberately seed an orphan for the old UID before restoring protection.
	stale := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: stopped.Name, Namespace: api.SystemNamespace}, Spec: stopped.Spec}
	if err := mgr.GetClient().Create(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return count("team-a", "web") > beforeDelete+1 })
	if err := mgr.GetAPIReader().Get(ctx, client.ObjectKeyFromObject(replacement), &got); err != nil || got.UID != replacement.UID {
		t.Fatalf("replacement lookup: %v", err)
	}
	if err := mgr.GetAPIReader().Get(ctx, client.ObjectKey{Namespace: api.SystemNamespace, Name: api.ControlName(replacement.UID)}, &control); !apierrors.IsNotFound(err) {
		t.Fatalf("unexpected control for the replacement: %v", err)
	}
	if namespaceWrites.Load() != 0 {
		t.Fatal("manager wrote namespaces")
	}
	if err = hooks.Delete(ctx, reg.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestNamespacesAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "admission-test"}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	if err := actors.provisioner.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	ref := api.ApplicationReference{Namespace: app.Namespace, Name: app.Name, UID: app.UID}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: ref, Intent: api.IntentStopped}}
	if err := actors.provisioner.Create(ctx, control); err != nil {
		t.Fatal(err)
	}
	app.Spec.Image = "nginx:edited"
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := actors.writer.Get(ctx, client.ObjectKeyFromObject(control), &api.ApplicationControl{}); !apierrors.IsForbidden(err) {
		t.Fatalf("writer can access protected control: %v", err)
	}
	if err := actors.writer.Get(ctx, client.ObjectKey{Namespace: api.SystemNamespace, Name: app.Name}, &api.Application{}); !apierrors.IsForbidden(err) {
		t.Fatalf("writer can read another namespace: %v", err)
	}
	if err := actors.manager.Get(ctx, client.ObjectKeyFromObject(control), &api.ApplicationControl{}); err != nil {
		t.Fatal(err)
	}
	if err := actors.writer.Delete(ctx, app); !apierrors.IsForbidden(err) {
		t.Fatalf("writer can replace an instance: %v", err)
	}
}
