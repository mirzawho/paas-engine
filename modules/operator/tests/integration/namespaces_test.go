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
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/rest"
	toolscache "k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

type recordingReader struct {
	client.Reader
	keys []client.ObjectKey
}

func (r *recordingReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	r.keys = append(r.keys, key)
	return r.Reader.Get(ctx, key, obj, opts...)
}

// Observe a real informer event with an empty queue, independent of startup
// requests, controller retries and unrelated events. Exercise the same mapping
// and reconciler as the manager, against the live API.
func observeControl(t *testing.T, ctx context.Context, mgr ctrl.Manager, app *api.Application, change string) func() {
	t.Helper()
	informer, err := mgr.GetCache().GetInformer(ctx, &api.ApplicationControl{}, cache.BlockUntilSynced(false))
	if err != nil {
		t.Fatal(err)
	}
	observed := make(chan *api.ApplicationControl, 1)
	collect := func(obj any) {
		if tombstone, ok := obj.(toolscache.DeletedFinalStateUnknown); ok {
			obj = tombstone.Obj
		}
		if c, ok := obj.(*api.ApplicationControl); ok && c.Name == api.ControlName(app.UID) {
			select {
			case observed <- c.DeepCopy():
			default:
			}
		}
	}
	callbacks := toolscache.ResourceEventHandlerFuncs{AddFunc: collect}
	switch change {
	case "update":
		callbacks = toolscache.ResourceEventHandlerFuncs{UpdateFunc: func(old, current any) {
			if old.(*api.ApplicationControl).Spec.Intent != current.(*api.ApplicationControl).Spec.Intent {
				collect(current)
			}
		}}
	case "delete":
		callbacks = toolscache.ResourceEventHandlerFuncs{DeleteFunc: collect}
	}
	listener, err := informer.AddEventHandler(callbacks)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		defer informer.RemoveEventHandler(listener)
		var c *api.ApplicationControl
		select {
		case c = <-observed:
		case <-time.After(25 * time.Second):
			t.Fatal("missing control event")
		}
		if c.Spec.ApplicationRef.UID != app.UID || (change == "update" && c.Spec.Intent != api.IntentRunning) || (change != "update" && c.Spec.Intent != api.IntentStopped) {
			t.Fatal("unexpected control identity or intent")
		}
		recorder := &recordingReader{Reader: mgr.GetAPIReader()}
		reconciler := controller.ApplicationReconciler{Client: mgr.GetClient(), Reader: recorder, Protected: func(context.Context) error { return nil }}
		queue := workqueue.NewTypedRateLimitingQueue(workqueue.DefaultTypedControllerRateLimiter[ctrl.Request]())
		defer queue.ShutDown()
		switch change {
		case "delete":
			reconciler.ControlEvents().Delete(ctx, event.DeleteEvent{Object: c}, queue)
		case "update":
			old := c.DeepCopy()
			old.Spec.Intent = api.IntentStopped
			reconciler.ControlEvents().Update(ctx, event.UpdateEvent{ObjectOld: old, ObjectNew: c}, queue)
		default:
			reconciler.ControlEvents().Create(ctx, event.CreateEvent{Object: c}, queue)
		}
		if queue.Len() != 1 {
			t.Fatalf("expected one request, got %d", queue.Len())
		}
		req, _ := queue.Get()
		defer queue.Done(req)
		if req.NamespacedName != client.ObjectKeyFromObject(app) {
			t.Fatalf("unexpected request %v", req)
		}
		recorder.keys = nil
		if _, err := reconciler.Reconcile(ctx, req); err != nil {
			t.Fatal(err)
		}
		expected := []client.ObjectKey{req.NamespacedName, client.ObjectKeyFromObject(c)}
		if len(recorder.keys) < len(expected) || !slices.Equal(recorder.keys[:len(expected)], expected) {
			t.Fatalf("unexpected control reconciliation reads %v", recorder.keys)
		}
		name, err := controller.ResourceName(app.Name, "deployment")
		if err != nil {
			t.Fatal(err)
		}
		deploymentKey := client.ObjectKey{Namespace: app.Namespace, Name: name}
		serviceName, err := controller.ResourceName(app.Name, "service")
		if err != nil {
			t.Fatal(err)
		}
		serviceKey := client.ObjectKey{Namespace: app.Namespace, Name: serviceName}
		for _, key := range recorder.keys[len(expected):] {
			if key != expected[0] && key != expected[1] && key != deploymentKey && key != serviceKey {
				t.Fatalf("unexpected workload read %v", key)
			}
		}
	}
}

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
	var appWatch, controlWatch io.ReadCloser
	var interruptControl atomic.Bool
	var reconnectAttempt, relisted, expireApps, resyncedApps atomic.Bool

	resumeControl := make(chan struct{})
	controlReads := map[string]int{}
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
			if req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/applicationcontrols/") {
				mu.Lock()
				controlReads[req.URL.Path]++
				mu.Unlock()
			}
			if strings.HasSuffix(req.URL.Path, "/applicationcontrols") && reconnectAttempt.Load() && (req.URL.Query().Get("watch") != "true" || req.URL.Query().Get("sendInitialEvents") == "true") {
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
			if req.URL.Query().Get("watch") == "true" && strings.HasSuffix(req.URL.Path, "/applicationcontrols") && interruptControl.CompareAndSwap(true, false) {
				reconnectAttempt.Store(true)
				select {
				case <-resumeControl:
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
			if err == nil && req.URL.Query().Get("watch") == "true" && strings.HasSuffix(req.URL.Path, "/applicationcontrols") {
				mu.Lock()
				controlWatch = resp.Body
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
	fixture, err := client.New(cfg, client.Options{Scheme: mgr.GetScheme()})
	if err != nil {
		t.Fatal(err)
	}
	makeApp := func(ns, name string) *api.Application {
		return &api.Application{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	}
	a := makeApp("team-a", "web")
	worker := makeApp("team-a", "worker")
	for _, app := range []*api.Application{a, worker, makeApp(api.SystemNamespace, "web")} {
		if err := fixture.Create(ctx, app); err != nil {
			t.Fatal(err)
		}
	}
	stopped := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(a.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: a.Namespace, Name: a.Name, UID: a.UID}, Intent: api.IntentStopped}}
	if err := fixture.Create(ctx, stopped); err != nil {
		t.Fatal(err)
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
			candidate := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName("fixture-probe"), Namespace: api.SystemNamespace},
				Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: "team-a", Name: "fixture-probe", UID: "fixture-probe"}, Intent: api.IntentStopped}}
			err := fixture.Create(ctx, candidate, client.DryRunAll)
			if apierrors.IsInternalError(err) && strings.Contains(err.Error(), "failed calling webhook") && strings.Contains(err.Error(), `service "paas-engine-webhook" not found`) {
				return false, nil
			}
			return err == nil, err
		})
	}
	controlCount := func(app *api.Application) int {
		mu.Lock()
		defer mu.Unlock()
		return controlReads["/apis/"+api.GroupVersion.String()+"/namespaces/"+api.SystemNamespace+"/applicationcontrols/"+api.ControlName(app.UID)]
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
			observation := live.Status.ObservedControl
			if app.UID == stopped.Spec.ApplicationRef.UID {
				return observation != nil && observation.UID == stopped.UID && observation.Generation == stopped.Generation
			}
			return observation == nil
		})
		recorder := &recordingReader{Reader: fixture}
		reconciler := controller.ApplicationReconciler{Client: fixture, Reader: recorder, Protected: func(context.Context) error { return nil }}
		if _, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		expected := []client.ObjectKey{key, {Namespace: api.SystemNamespace, Name: api.ControlName(app.UID)}}
		if app.UID == stopped.Spec.ApplicationRef.UID {
			// A stopped control checks only its own Deployment and route.
			name, err := controller.ResourceName(app.Name, "deployment")
			if err != nil {
				t.Fatal(err)
			}
			serviceName, err := controller.ResourceName(app.Name, "service")
			if err != nil {
				t.Fatal(err)
			}
			expected = append(expected, client.ObjectKey{Namespace: app.Namespace, Name: name}, client.ObjectKey{Namespace: app.Namespace, Name: serviceName}, key, expected[1])
			// The separate drain observation rereads the owned Deployment.
			expected = append(expected, client.ObjectKey{Namespace: app.Namespace, Name: name})
		}
		// The status writer verifies the live Application and control before
		// publishing. The existing observation makes this pass a no-op.
		expected = append(expected, key, expected[1])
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
		return count("team-a", "web") > 0 && count("team-a", "worker") > 0 && count(api.SystemNamespace, "web") > 0
	})
	// Simulate a broken Application watch and wait for the same manager to reconnect.
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return appWatch != nil })
	mu.Lock()
	oldWatch, beforeWatch := appWatch, watchCount
	mu.Unlock()
	beforeResync := controlCount(a)
	expireApps.Store(true)
	if err := oldWatch.Close(); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return watchCount > beforeWatch && resyncedApps.Load() })
	poll(func() bool { return controlCount(a) > beforeResync })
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
		return controlCount(b) > 0 && failedReads.Load() == 1 && count("team-a", "web") > beforeEdit+1 && controlCount(a) > 0
	})
	assertReads(a)
	assertReads(b)
	var control api.ApplicationControl
	if err := fixture.Get(ctx, client.ObjectKeyFromObject(stopped), &control); err != nil || control.Spec.Intent != api.IntentStopped {
		t.Fatalf("stop changed after edit: %v", err)
	}
	var got api.Application
	if err = fixture.Get(ctx, client.ObjectKeyFromObject(b), &got); err != nil || got.UID != b.UID {
		t.Fatalf("wrong application: %v", err)
	}
	for _, ns := range []string{"team-a", "team-b", api.SystemNamespace} {
		var pods corev1.PodList
		if err := fixture.List(ctx, &pods, client.InNamespace(ns)); err != nil || len(pods.Items) != 0 {
			t.Fatalf("unexpected pods in %s: %v", ns, err)
		}
	}
	// Interrupt only the control stream. A control GET can only come from
	// Reconcile, not the event mapper or the separate fixture client.
	// Use a quiet key with no previous control or application edits. Only the
	// recovered control snapshot names this worker. Synchronize its first read
	// before cutting the stream so initial list traffic cannot satisfy the test.
	poll(func() bool { return controlCount(worker) > 0 })
	poll(func() bool { mu.Lock(); defer mu.Unlock(); return controlWatch != nil })
	interruptControl.Store(true)
	mu.Lock()
	oldControlWatch := controlWatch
	mu.Unlock()
	if err := oldControlWatch.Close(); err != nil {
		t.Fatal(err)
	}
	poll(reconnectAttempt.Load)
	if err := removeRegistration(); err != nil {
		t.Fatal(err)
	}
	missed := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(worker.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: worker.Namespace, Name: worker.Name, UID: worker.UID}, Intent: api.IntentStopped}}
	if err := fixture.Create(ctx, missed); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	recovered := observeControl(t, ctx, mgr, worker, "create")
	beforeRecovery := controlCount(worker)
	close(resumeControl)
	recovered()
	poll(func() bool { return controlCount(worker) > beforeRecovery })
	if !relisted.Load() {
		t.Fatal("control event arrived without a fresh snapshot")
	}
	if err := removeRegistration(); err != nil {
		t.Fatal(err)
	}
	updated := observeControl(t, ctx, mgr, worker, "update")
	beforeUpdate := controlCount(worker)
	missed.Spec.Intent = api.IntentRunning
	if err := fixture.Update(ctx, missed); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	updated()
	poll(func() bool { return controlCount(worker) > beforeUpdate })
	if err := fixture.Delete(ctx, missed); err != nil {
		t.Fatal(err)
	}
	finish()
	beforeRestart := controlCount(a)
	mgr, err = operatormanager.New(observed, o)
	if err != nil {
		t.Fatal(err)
	}
	start()
	poll(func() bool { return controlCount(a) > beforeRestart && controlCount(b) > 0 })
	if err := fixture.Get(ctx, client.ObjectKeyFromObject(stopped), &control); err != nil || control.Spec.Intent != api.IntentStopped {
		t.Fatalf("stopped intent after restart: %v", err)
	}
	// A control deletion must schedule the same live instance. Administrative
	// fixture writes stay separate from the manager's workload behavior.
	deleted := observeControl(t, ctx, mgr, a, "delete")
	beforeDelete := controlCount(a)
	if err := fixture.Delete(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	deleted()
	poll(func() bool { return controlCount(a) > beforeDelete })
	if err := removeRegistration(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Delete(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Delete(ctx, worker); err != nil {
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
	// Deliberately seed an orphan for the old UID before restoring protection.
	stale := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: stopped.Name, Namespace: api.SystemNamespace}, Spec: stopped.Spec}
	if err := fixture.Create(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return controlCount(replacement) > 0 })
	assertReads(replacement)
	if err := fixture.Get(ctx, client.ObjectKeyFromObject(replacement), &got); err != nil || got.UID != replacement.UID {
		t.Fatalf("replacement lookup: %v", err)
	}
	if err := fixture.Get(ctx, client.ObjectKey{Namespace: api.SystemNamespace, Name: api.ControlName(replacement.UID)}, &control); !apierrors.IsNotFound(err) {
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
