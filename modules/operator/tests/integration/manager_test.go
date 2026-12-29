package integration

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/controller-runtime/pkg/client"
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

func TestManager(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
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
	mgr, err := operatormanager.New(cfg, o)
	if err != nil {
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
	poll(func() bool { return status("/readyz") == http.StatusOK })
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
	second, err := operatormanager.New(cfg, o2)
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
	if err := kube.AdmissionregistrationV1().ValidatingWebhookConfigurations().Delete(ctx, registration.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	poll(func() bool { return status("/readyz") != http.StatusOK })
	stop()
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
}
