package integration

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	"github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	operatormanager "github.com/mirzawho/paas-engine/modules/operator/internal/manager"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/rest"

	ctrl "sigs.k8s.io/controller-runtime"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

type recordingReader struct {
	client.Reader
	keys []client.ObjectKey
}

func (r *recordingReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	r.keys = append(r.keys, key)
	return r.Reader.Get(ctx, key, obj, opts...)
}

func TestNamespaces(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	for _, ns := range []string{systemNamespace, "team-a"} {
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
	var interruptWatch atomic.Bool
	var reconnectAttempt, relisted, expireApps, resyncedApps atomic.Bool

	resumeWatch := make(chan struct{})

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
			if strings.HasSuffix(req.URL.Path, "/applications") && reconnectAttempt.Load() && (req.URL.Query().Get("watch") != "true" || req.URL.Query().Get("sendInitialEvents") == "true") {
				relisted.Store(true)
			}
			if strings.HasSuffix(req.URL.Path, "/applications") && expireApps.Load() && req.URL.Query().Get("watch") == "true" {
				if expireApps.CompareAndSwap(true, false) {
					return &http.Response{StatusCode: http.StatusGone, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Expired","code":410}`)), Request: req}, nil
				}
			}
			if strings.HasSuffix(req.URL.Path, "/applications") && (req.URL.Query().Get("sendInitialEvents") == "true" || req.URL.Query().Get("watch") != "true") {
				mu.Lock()
				if watchCount > 0 {
					resyncedApps.Store(true)
				}
				mu.Unlock()
			}
			if req.URL.Query().Get("watch") == "true" && strings.HasSuffix(req.URL.Path, "/applications") && interruptWatch.CompareAndSwap(true, false) {
				reconnectAttempt.Store(true)
				select {
				case <-resumeWatch:
					// Expire the previous resource version to force a fresh snapshot.
					return &http.Response{StatusCode: http.StatusGone, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Expired","code":410}`)), Request: req}, nil
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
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
	o := config.Options{HealthAddress: net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t))), AdmissionHost: "127.0.0.1", AdmissionPort: freePort(t), CertDir: dir, LeaderElection: true, LeaderElectionID: "test-namespaces", LeaderElectionNamespace: systemNamespace, ShutdownTimeout: 5 * time.Second}
	mgr, err := operatormanager.New(observed, o)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := client.New(cfg, client.Options{Scheme: mgr.GetScheme()})
	if err != nil {
		t.Fatal(err)
	}
	makeApp := func(ns, name string) *api.Application {
		return &api.Application{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Spec: api.ApplicationSpec{Replicas: new(int32), Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	}
	a := makeApp("team-a", "web")
	worker := makeApp("team-a", "worker")
	for _, app := range []*api.Application{a, worker, makeApp(systemNamespace, "web")} {
		if err := fixture.Create(ctx, app); err != nil {
			t.Fatal(err)
		}
	}
	start := func() func() {
		mctx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- mgr.Start(mctx) }()
		finish := sync.OnceFunc(func() {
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
		t.Cleanup(finish)
		return finish
	}
	finish := start()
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
	// Deletion and admission-cache propagation are independent in envtest.
	// Probe the same resource type without persisting an extra watch event.
	removeRegistration := func() error {
		if err := hooks.Delete(ctx, reg.Name, metav1.DeleteOptions{}); err != nil {
			return err
		}
		return wait.PollUntilContextTimeout(ctx, 50*time.Millisecond, 5*time.Second, true, func(ctx context.Context) (bool, error) {
			candidate := makeApp("team-a", "fixture-probe")
			err := fixture.Create(ctx, candidate, client.DryRunAll)
			if apierrors.IsInternalError(err) && strings.Contains(err.Error(), "failed calling webhook") && strings.Contains(err.Error(), `service "paas-engine-webhook" not found`) {
				return false, nil
			}
			return err == nil, err
		})
	}
	assertReads := func(app *api.Application) {
		t.Helper()
		key := client.ObjectKeyFromObject(app)
		// The manager's first read does not imply the status write has
		// completed. Isolate the subsequent no-op before counting its reads.
		poll(func() bool {
			var live api.Application
			if err := fixture.Get(ctx, key, &live); err != nil {
				t.Fatal(err)
			}
			ready := apiMeta.FindStatusCondition(live.Status.Conditions, "Ready")
			if live.UID != app.UID || live.Generation != app.Generation || live.Status.ObservedGeneration != app.Generation || ready == nil || ready.ObservedGeneration != app.Generation || ready.Status != metav1.ConditionFalse {
				return false
			}
			return live.Status.Replicas != nil && *live.Status.Replicas == 0 && apiMeta.IsStatusConditionTrue(live.Status.Conditions, "Stopped")
		})
		recorder := &recordingReader{Reader: fixture}
		reconciler := controller.ApplicationReconciler{Client: fixture, Reader: recorder, Protected: func(context.Context) error { return nil }}
		if _, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		dep, err := controller.ResourceName(app.Name, "deployment")
		if err != nil {
			t.Fatal(err)
		}
		service, err := controller.ResourceName(app.Name, "service")
		if err != nil {
			t.Fatal(err)
		}
		deploymentKey := client.ObjectKey{Namespace: app.Namespace, Name: dep}
		expected := []client.ObjectKey{key, deploymentKey, {Namespace: app.Namespace, Name: service}, key, deploymentKey, key}
		if !slices.Equal(recorder.keys, expected) {
			t.Fatalf("reconciliation of %v read %v, want %v", key, recorder.keys, expected)
		}
	}
	count := func(ns, name string) int {
		mu.Lock()
		defer mu.Unlock()
		return reads["/apis/"+api.GroupVersion.String()+"/namespaces/"+ns+"/applications/"+name]
	}
	poll(func() bool {
		return count("team-a", "web") > 0 && count("team-a", "worker") > 0 && count(systemNamespace, "web") > 0
	})
	// Simulate a broken Application watch and wait for the same manager to reconnect.
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return appWatch != nil })
	mu.Lock()
	oldWatch, beforeWatch := appWatch, watchCount
	mu.Unlock()
	beforeResync := count(a.Namespace, a.Name)
	expireApps.Store(true)
	if err := oldWatch.Close(); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return watchCount > beforeWatch && resyncedApps.Load() })
	poll(func() bool { return count(a.Namespace, a.Name) > beforeResync })
	if err = removeRegistration(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Get(ctx, client.ObjectKeyFromObject(a), a); err != nil {
		t.Fatal(err)
	}
	beforeEdit := count("team-a", "web")
	failNext.Store(true)
	a.Spec.Image = "nginx:edited"
	if err := fixture.Update(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err = kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-b"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	b := makeApp("team-b", "web")
	if err = fixture.Create(ctx, b); err != nil {
		t.Fatal(err)
	}
	if b.UID == a.UID || b.UID == "" {
		t.Fatal("same-name Applications did not have distinct UIDs")
	}
	missing := makeApp("not-provisioned", "web")
	if err = fixture.Create(ctx, missing); err == nil {
		t.Fatal("created application in missing namespace")
	}
	if _, err = hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool {
		return count(b.Namespace, b.Name) > 0 && failedReads.Load() == 1 && count("team-a", "web") > beforeEdit+1 && count(a.Namespace, a.Name) > 0
	})
	assertReads(a)
	assertReads(b)
	var got api.Application
	if err = fixture.Get(ctx, client.ObjectKeyFromObject(b), &got); err != nil || got.UID != b.UID {
		t.Fatalf("wrong application: %v", err)
	}
	for _, ns := range []string{"team-a", "team-b", systemNamespace} {
		var pods corev1.PodList
		if err := fixture.List(ctx, &pods, client.InNamespace(ns)); err != nil || len(pods.Items) != 0 {
			t.Fatalf("unexpected pods in %s: %v", ns, err)
		}
	}
	// Hold the reconnect until a replica update is missed, then expire the
	// old version and require the fresh snapshot to schedule that update.
	assertReads(worker)
	interruptWatch.Store(true)
	mu.Lock()
	oldWatch = appWatch
	mu.Unlock()
	if err := oldWatch.Close(); err != nil {
		t.Fatal(err)
	}
	poll(reconnectAttempt.Load)
	if err := removeRegistration(); err != nil {
		t.Fatal(err)
	}
	workerKey := client.ObjectKeyFromObject(worker)
	if err := fixture.Get(ctx, workerKey, worker); err != nil {
		t.Fatal(err)
	}
	worker.Spec.Replicas = new(int32(1))
	if err := fixture.Update(ctx, worker); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	beforeRecovery := count(worker.Namespace, worker.Name)
	close(resumeWatch)
	poll(func() bool {
		var live api.Application
		return relisted.Load() && count(worker.Namespace, worker.Name) > beforeRecovery && fixture.Get(ctx, workerKey, &live) == nil && live.Status.ObservedGeneration == worker.Generation && apiMeta.IsStatusConditionFalse(live.Status.Conditions, "Stopped")
	})
	depName, err := controller.ResourceName(worker.Name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: worker.Namespace, Name: depName}}
	if err := fixture.Get(ctx, client.ObjectKeyFromObject(dep), dep); err != nil || !metav1.IsControlledBy(dep, worker) {
		t.Fatal("missed Application update was not reconciled", err)
	}
	finish()
	beforeRestart := count(a.Namespace, a.Name)
	mgr, err = operatormanager.New(observed, o)
	if err != nil {
		t.Fatal(err)
	}
	start()
	poll(func() bool { return count(a.Namespace, a.Name) > beforeRestart && count(b.Namespace, b.Name) > 0 })
	assertReads(a)
	beforeDelete := count(a.Namespace, a.Name)
	if err := fixture.Delete(ctx, a); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return count(a.Namespace, a.Name) > beforeDelete })
	if err := removeRegistration(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Delete(ctx, worker); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Delete(ctx, dep); err != nil {
		t.Fatal(err)
	}
	// envtest runs no namespace controller. The fixture explicitly completes
	// namespace finalization after removing its contents.
	namespaces := kube.CoreV1().Namespaces()
	original, err := namespaces.Get(ctx, a.Namespace, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := namespaces.Delete(ctx, a.Namespace, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	terminating, err := namespaces.Get(ctx, a.Namespace, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	terminating.Spec.Finalizers = nil
	if _, err := namespaces.Finalize(ctx, terminating, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	recreated, err := namespaces.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: a.Namespace}}, metav1.CreateOptions{})
	if err != nil || recreated.UID == original.UID {
		t.Fatalf("namespace recreation failed: %v", err)
	}
	replacement := makeApp(a.Namespace, a.Name)
	if err := fixture.Create(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	if replacement.UID == a.UID {
		t.Fatal("replacement reused the old UID")
	}
	// A stale UID precondition cannot remove a same-name replacement.
	if err := fixture.Delete(ctx, replacement.DeepCopy(), client.Preconditions{UID: &a.UID}); !apierrors.IsConflict(err) {
		t.Fatal("stale delete was accepted", err)
	}
	if _, err := hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return count(replacement.Namespace, replacement.Name) > 0 })
	assertReads(replacement)
	if err := fixture.Get(ctx, client.ObjectKeyFromObject(replacement), &got); err != nil || got.UID != replacement.UID {
		t.Fatalf("replacement lookup: %v", err)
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
	if err := actors.writer.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Image = "nginx:edited"
	if err := actors.writer.Update(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := actors.writer.Get(ctx, client.ObjectKey{Namespace: systemNamespace, Name: app.Name}, &api.Application{}); !apierrors.IsForbidden(err) {
		t.Fatalf("writer can read another namespace: %v", err)
	}
	if err := actors.reader.Get(ctx, client.ObjectKeyFromObject(app), &api.Application{}); err != nil {
		t.Fatal(err)
	}
	if err := actors.reader.Delete(ctx, app.DeepCopy()); !apierrors.IsForbidden(err) {
		t.Fatal("reader can delete Application", err)
	}
	if err := actors.writer.Delete(ctx, app); err != nil {
		t.Fatal(err)
	}
}
