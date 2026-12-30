package integration

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	admission "k8s.io/api/admission/v1"
	appsv1 "k8s.io/api/apps/v1"
	auth "k8s.io/api/authentication/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	operatormanager "github.com/mirzawho/paas-engine/modules/operator/internal/manager"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	toolscache "k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestManagerSignal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: api.SystemNamespace}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ca := servingIdentity(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600); err != nil {
		t.Fatal(err)
	}
	// This kubeconfig contains only the disposable envtest identity.
	kubeconfig := clientcmdapi.NewConfig()
	kubeconfig.Clusters["test"] = &clientcmdapi.Cluster{Server: cfg.Host, CertificateAuthorityData: cfg.CAData}
	kubeconfig.AuthInfos["test"] = &clientcmdapi.AuthInfo{ClientCertificateData: cfg.CertData, ClientKeyData: cfg.KeyData}
	kubeconfig.Contexts["test"] = &clientcmdapi.Context{Cluster: "test", AuthInfo: "test"}
	kubeconfig.CurrentContext = "test"
	path := filepath.Join(dir, "kubeconfig")
	if err := clientcmd.WriteToFile(*kubeconfig, path); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "manager")
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/manager").CombinedOutput(); err != nil {
		t.Fatalf("build manager: %v: %s", err, output)
	}
	health := net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	cmd := exec.Command(binary, "--health-address="+health, "--admission-host=127.0.0.1", "--admission-port="+strconv.Itoa(freePort(t)), "--admission-cert-dir="+dir, "--shutdown-timeout=5s")
	cmd.Env = append(os.Environ(), "KUBECONFIG="+path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	processExited := false
	t.Cleanup(func() {
		if !processExited {
			_ = cmd.Process.Kill()
			<-done
		}
	})
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 15*time.Second, true, func(context.Context) (bool, error) {
		r, err := http.Get("http://" + health + "/healthz")
		if err != nil {
			return false, nil
		}
		defer r.Body.Close()
		return r.StatusCode == http.StatusOK, nil
	}); err != nil {
		t.Fatal("manager process did not become live")
	}
	if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		lease, err := kube.CoordinationV1().Leases(api.SystemNamespace).Get(ctx, "paas-engine-operator.paas.mhmirzaei.ir", metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return lease.Spec.HolderIdentity != nil && *lease.Spec.HolderIdentity != "", nil
	}); err != nil {
		t.Fatal("manager did not acquire the Lease")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		processExited = true
		if err != nil {
			t.Fatalf("SIGTERM shutdown: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("SIGTERM shutdown timed out")
	}
}

func checkManagerAdmission(t *testing.T, ctx context.Context, o config.Options, ca []byte, app *api.Application) {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		t.Fatal("invalid fixture certificate")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: webhook.ServiceDNS, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	c := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	address := "https://" + net.JoinHostPort(o.AdmissionHost, strconv.Itoa(o.AdmissionPort)) + webhook.Path
	control := api.ApplicationControl{TypeMeta: metav1.TypeMeta{APIVersion: api.GroupVersion.String(), Kind: "ApplicationControl"}, ObjectMeta: metav1.ObjectMeta{Namespace: api.SystemNamespace, Name: api.ControlName(app.UID)}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Namespace: app.Namespace, Name: app.Name, UID: app.UID}, Intent: api.IntentRunning}}
	check := func(group string, allow bool) {
		t.Helper()
		raw, err := json.Marshal(control)
		if err != nil {
			t.Fatal(err)
		}
		review := admission.AdmissionReview{TypeMeta: metav1.TypeMeta{APIVersion: "admission.k8s.io/v1", Kind: "AdmissionReview"}, Request: &admission.AdmissionRequest{
			UID: "test-request", Kind: metav1.GroupVersionKind{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Kind: "ApplicationControl"},
			Resource:  metav1.GroupVersionResource{Group: api.GroupVersion.Group, Version: api.GroupVersion.Version, Resource: "applicationcontrols"},
			Namespace: control.Namespace, Name: control.Name, Operation: admission.Create, UserInfo: auth.UserInfo{Username: "fixture", Groups: []string{group}}, Object: runtime.RawExtension{Raw: raw},
		}}
		payload, err := json.Marshal(review)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result admission.AdmissionReview
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Response == nil || result.Response.UID != review.Request.UID || result.Response.Allowed != allow {
			t.Fatal("unexpected manager admission response")
		}
	}
	check(webhook.Provisioners, true)
	check(webhook.Writers, false)
	control.Spec.ApplicationRef.UID = "old-uid"
	control.Name = api.ControlName(control.Spec.ApplicationRef.UID)
	check(webhook.Provisioners, false)
}

type managerTransport func(*http.Request) (*http.Response, error)

func (f managerTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type pendingRead struct {
	hold             atomic.Bool
	started, stopped chan struct{}
}

func observeReads(cfg *rest.Config, count *atomic.Int32, blocked *atomic.Bool, active *pendingRead) *rest.Config {
	copy := rest.CopyConfig(cfg)
	copy.Wrap(func(base http.RoundTripper) http.RoundTripper {
		return managerTransport(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/applications/observed") {
				count.Add(1)
				if active != nil && active.hold.CompareAndSwap(true, false) {
					close(active.started)
					select {
					case <-req.Context().Done():
						close(active.stopped)
						return nil, req.Context().Err()
					case <-time.After(12 * time.Second):
						return nil, errors.New("fixture read not canceled")
					}
				}
			}
			if blocked != nil && req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/applicationcontrols") && blocked.Load() {
				return nil, errors.New("fixture control cache unavailable")
			}
			return base.RoundTrip(req)
		})
	})
	return copy
}
func TestManager(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	for _, ns := range []string{api.SystemNamespace, "other"} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	ca := servingIdentity(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600); err != nil {
		t.Fatal(err)
	}
	health := freePort(t)
	o := config.Options{HealthAddress: net.JoinHostPort("127.0.0.1", strconv.Itoa(health)), AdmissionHost: "127.0.0.1", AdmissionPort: freePort(t), CertDir: dir, LeaderElection: true, LeaderElectionID: "test-manager", LeaderElectionNamespace: api.SystemNamespace, ShutdownTimeout: 5 * time.Second}
	missingCert := o
	missingCert.CertDir = t.TempDir()
	if _, err := operatormanager.New(cfg, missingCert); err == nil {
		t.Fatal("missing serving certificate accepted")
	}
	var primary, standby atomic.Int32
	var blocked atomic.Bool
	blocked.Store(true)
	active := &pendingRead{started: make(chan struct{}), stopped: make(chan struct{})}
	mgr, err := operatormanager.New(observeReads(cfg, &primary, &blocked, active), o)
	if err != nil {
		t.Fatal(err)
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "observed", Namespace: "other"}, Spec: api.ApplicationSpec{Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	if err := mgr.GetClient().Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	// Seed controls outside and inside the installation namespace before protection is registered.
	for _, ns := range []string{api.SystemNamespace, "other"} {
		c := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: "test-control", Namespace: ns}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: "app", Namespace: "other", UID: "uid"}, Intent: api.IntentStopped}}
		if err := mgr.GetAPIReader().Get(ctx, client.ObjectKeyFromObject(c), &api.ApplicationControl{}); err == nil {
			t.Fatal("unexpected control")
		}
		if err := mgr.GetClient().Create(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	managerCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- mgr.Start(managerCtx) }()
	firstStopped := false
	t.Cleanup(func() {
		if firstStopped {
			return
		}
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
	url := "http://" + o.HealthAddress
	status := func(path string) int {
		r, err := http.Get(url + path)
		if err != nil {
			return 0
		}
		defer r.Body.Close()
		return r.StatusCode
	}
	poll := func(f func() bool) {
		t.Helper()
		if err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 20*time.Second, true, func(context.Context) (bool, error) { return f(), nil }); err != nil {
			t.Fatal(err)
		}
	}
	poll(func() bool { return status("/healthz") == http.StatusOK })
	if status("/readyz") == http.StatusOK {
		t.Fatal("ready without registration")
	}
	// Do not call GetWebhookServer from the test. That would register the
	// runnable on behalf of the manager and mask missing startup wiring.
	poll(func() bool {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(o.AdmissionHost, strconv.Itoa(o.AdmissionPort)), time.Second)
		if err != nil {
			return false
		}
		return conn.Close() == nil
	})
	registration, err := webhook.Registration(ca)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations().Create(ctx, registration, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if status("/readyz") == http.StatusOK {
		t.Fatal("ready despite blocked control cache")
	}
	blocked.Store(false)
	poll(func() bool { return status("/readyz") == http.StatusOK })
	checkManagerAdmission(t, ctx, o, ca, app)
	poll(func() bool { return primary.Load() > 0 })
	hooks := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations()
	live, err := hooks.Get(ctx, registration.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ignore := admissionv1.Ignore
	live.Webhooks[0].FailurePolicy = &ignore
	live, err = hooks.Update(ctx, live, metav1.UpdateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") != http.StatusOK })
	fail := admissionv1.Fail
	live.Webhooks[0].FailurePolicy = &fail
	if _, err := hooks.Update(ctx, live, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") == http.StatusOK })
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") != http.StatusOK })
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") == http.StatusOK })
	var controls api.ApplicationControlList
	if err := mgr.GetClient().List(ctx, &controls); err != nil {
		t.Fatal(err)
	}
	if len(controls.Items) != 1 || controls.Items[0].Namespace != api.SystemNamespace {
		t.Fatalf("control watch escaped system namespace: %+v", controls.Items)
	}
	o2 := o
	o2.AdmissionPort = freePort(t)
	o2.HealthAddress = net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	second, err := operatormanager.New(observeReads(cfg, &standby, nil, nil), o2)
	if err != nil {
		t.Fatal(err)
	}
	ctx2, stop2 := context.WithCancel(ctx)
	done2 := make(chan error, 1)
	go func() { done2 <- second.Start(ctx2) }()
	t.Cleanup(func() {
		stop2()
		select {
		case err := <-done2:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("second manager did not stop")
		}
	})
	select {
	case <-mgr.Elected():
	case <-ctx.Done():
		t.Fatal("first manager did not acquire lease")
	}
	select {
	case <-second.Elected():
		t.Fatal("two managers acquired one lease")
	case <-time.After(time.Second):
	}
	before := primary.Load()
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "owned", Namespace: app.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}}, Spec: appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "owned"}}, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "owned"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}}}}}
	if err := mgr.GetClient().Create(ctx, dep); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return primary.Load() > before })
	// Capture only the status transition on this Deployment. The manager's
	// own queue can still contain startup events, so verify the same owner
	// handler used by Owns on an empty queue as well as the live reconcile.
	informer, err := mgr.GetCache().GetInformer(ctx, &appsv1.Deployment{})
	if err != nil {
		t.Fatal(err)
	}
	updates := make(chan event.UpdateEvent, 1)
	uid := dep.UID
	listener, err := informer.AddEventHandler(toolscache.ResourceEventHandlerFuncs{
		UpdateFunc: func(old, current any) {
			prev := old.(*appsv1.Deployment)
			next := current.(*appsv1.Deployment)
			if next.UID == uid && prev.Generation == next.Generation && prev.Status.ObservedGeneration != next.Status.ObservedGeneration {
				select {
				case updates <- event.UpdateEvent{ObjectOld: prev, ObjectNew: next}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer informer.RemoveEventHandler(listener)
	before = primary.Load()
	generation := dep.Generation
	dep.Status.ObservedGeneration = generation
	if err := mgr.GetClient().Status().Update(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if dep.Generation != generation {
		t.Fatal("status update changed generation")
	}
	queue := workqueue.NewTypedRateLimitingQueue(workqueue.DefaultTypedControllerRateLimiter[ctrl.Request]())
	defer queue.ShutDown()
	select {
	case update := <-updates:
		if update.ObjectNew.GetResourceVersion() != dep.ResourceVersion {
			t.Fatal("unexpected Deployment watch revision")
		}
		handler.EnqueueRequestForOwner(mgr.GetScheme(), mgr.GetRESTMapper(), &api.Application{}, handler.OnlyControllerOwner()).Update(ctx, update, queue)
	case <-time.After(25 * time.Second):
		t.Fatal("missing Deployment status event")
	}
	if queue.Len() != 1 {
		t.Fatalf("status event enqueued %d requests", queue.Len())
	}
	req, _ := queue.Get()
	queue.Done(req)
	if req.NamespacedName != client.ObjectKeyFromObject(app) {
		t.Fatalf("status event enqueued %v", req)
	}
	poll(func() bool { return primary.Load() > before })
	if standby.Load() != 0 {
		t.Fatal("standby reconciled before election")
	}
	if err := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations().Delete(ctx, registration.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") != http.StatusOK })
	if _, err := hooks.Create(ctx, registration, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") == http.StatusOK })
	active.hold.Store(true)
	dep.Annotations = map[string]string{"fixture": "trigger"}
	if err := mgr.GetClient().Update(ctx, dep); err != nil {
		t.Fatal(err)
	}
	select {
	case <-active.started:
	case <-time.After(5 * time.Second):
		t.Fatal("no active reconciliation")
	}
	stop()
	select {
	case <-active.stopped:
	case <-time.After(o.ShutdownTimeout):
		t.Fatal("manager did not cancel the active read")
	}
	select {
	case err := <-done:
		firstStopped = true
		if err != nil {
			t.Fatalf("first manager shutdown: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("first manager did not terminate")
	}
	select {
	case <-second.Elected():
	case <-time.After(30 * time.Second):
		t.Fatal("standby did not acquire the expired Lease")
	}

	poll(func() bool { return standby.Load() > 0 })
	if err := hooks.Delete(ctx, registration.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
}
