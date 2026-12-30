// Package manager wires admission, watches and workload reconciliation.
package manager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/watch"
	toolscache "k8s.io/client-go/tools/cache"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	"github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	"github.com/mirzawho/paas-engine/modules/operator/internal/webhook"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

// Protection checks the live registration, not a cached or locally intended copy.
func Protection(ctx context.Context, reader client.Reader, dir string) error {
	ca, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		return errors.New("admission trust unavailable")
	}
	want, err := webhook.Registration(ca)
	if err != nil {
		return err
	}
	var got admissionv1.ValidatingWebhookConfiguration
	if err := reader.Get(ctx, client.ObjectKey{Name: want.Name}, &got); err != nil {
		return fmt.Errorf("admission registration unavailable: %w", err)
	}
	if len(got.Webhooks) != 1 {
		return errors.New("admission registration has unexpected webhooks")
	}
	a, b := got.Webhooks[0], want.Webhooks[0]
	empty := func(s *metav1.LabelSelector) bool {
		return s == nil || len(s.MatchLabels) == 0 && len(s.MatchExpressions) == 0
	}
	if a.Name != b.Name || !reflect.DeepEqual(a.Rules, b.Rules) || !reflect.DeepEqual(a.FailurePolicy, b.FailurePolicy) ||
		!reflect.DeepEqual(a.SideEffects, b.SideEffects) || !reflect.DeepEqual(a.TimeoutSeconds, b.TimeoutSeconds) ||
		!reflect.DeepEqual(a.AdmissionReviewVersions, b.AdmissionReviewVersions) || !bytes.Equal(a.ClientConfig.CABundle, b.ClientConfig.CABundle) ||
		!reflect.DeepEqual(a.ClientConfig.Service, b.ClientConfig.Service) || a.ClientConfig.URL != nil ||
		!empty(a.NamespaceSelector) || !empty(a.ObjectSelector) || len(a.MatchConditions) != 0 {
		return errors.New("admission registration does not enforce the required policy")
	}
	return nil
}

// HasSynced only establishes initial synchronization. The informer still
// owns watches and retries. Track the latest attempt for each required kind
// so a failed reconnect cannot leave readiness permanently true.
type watchState struct {
	apps, controls, deployments, services atomic.Bool
}

func (s *watchState) newInformer(lw toolscache.ListerWatcher, obj runtime.Object, period time.Duration, indexers toolscache.Indexers) toolscache.SharedIndexInformer {
	var active *atomic.Bool
	switch obj.(type) {
	case *api.Application:
		active = &s.apps
	case *api.ApplicationControl:
		active = &s.controls
	case *appsv1.Deployment:
		active = &s.deployments
	case *corev1.Service:
		active = &s.services
	default:
		return toolscache.NewSharedIndexInformer(lw, obj, period, indexers)
	}
	return toolscache.NewSharedIndexInformer(s.observe(lw, active), obj, period, indexers)
}

func (s *watchState) observe(lw toolscache.ListerWatcher, active *atomic.Bool) *toolscache.ListWatch {
	original := toolscache.ToListerWatcherWithContext(lw)
	return &toolscache.ListWatch{
		ListWithContextFunc: original.ListWithContext,
		WatchFuncWithContext: func(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
			w, err := original.WatchWithContext(ctx, opts)
			active.Store(err == nil)
			return w, err
		},
	}
}

func New(cfg *rest.Config, o config.Options) (ctrl.Manager, error) {
	if cfg == nil {
		return nil, errors.New("a Kubernetes configuration is required")
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	s := runtime.NewScheme()
	if err := scheme.AddToScheme(s); err != nil {
		return nil, err
	}
	if err := api.AddToScheme(s); err != nil {
		return nil, err
	}
	reader, err := client.New(cfg, client.Options{Scheme: s})
	if err != nil {
		return nil, fmt.Errorf("create admission reader: %w", err)
	}
	server, tlsReady, err := webhook.NewServer(o.AdmissionHost, o.AdmissionPort, o.CertDir, reader)
	if err != nil {
		return nil, fmt.Errorf("configure admission: %w", err)
	}
	watches := &watchState{}
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: s, WebhookServer: server,
		Cache:                  cache.Options{NewInformer: watches.newInformer, ByObject: map[client.Object]cache.ByObject{&api.ApplicationControl{}: {Namespaces: map[string]cache.Config{api.SystemNamespace: {}}}}},
		HealthProbeBindAddress: o.HealthAddress, Metrics: metricsserver.Options{BindAddress: "0"},
		LeaderElection: o.LeaderElection, LeaderElectionID: o.LeaderElectionID, LeaderElectionNamespace: o.LeaderElectionNamespace,
		LeaderElectionResourceLock: "leases", GracefulShutdownTimeout: &o.ShutdownTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("create manager: %w", err)
	}
	// controller-runtime registers the webhook runnable lazily on first access.
	mgr.GetWebhookServer()
	apps, err := mgr.GetCache().GetInformer(context.Background(), &api.Application{}, cache.BlockUntilSynced(false))
	if err != nil {
		return nil, fmt.Errorf("create application informer: %w", err)
	}
	controls, err := mgr.GetCache().GetInformer(context.Background(), &api.ApplicationControl{}, cache.BlockUntilSynced(false))
	if err != nil {
		return nil, fmt.Errorf("create control informer: %w", err)
	}
	deployments, err := mgr.GetCache().GetInformer(context.Background(), &appsv1.Deployment{}, cache.BlockUntilSynced(false))
	if err != nil {
		return nil, fmt.Errorf("create deployment informer: %w", err)
	}
	services, err := mgr.GetCache().GetInformer(context.Background(), &corev1.Service{}, cache.BlockUntilSynced(false))
	if err != nil {
		return nil, fmt.Errorf("create service informer: %w", err)
	}
	protected := func(ctx context.Context) error {
		if !apps.HasSynced() || !controls.HasSynced() || !deployments.HasSynced() || !services.HasSynced() || !watches.apps.Load() || !watches.controls.Load() || !watches.deployments.Load() || !watches.services.Load() {
			return errors.New("required cache or watch is unavailable")
		}
		if err := tlsReady(nil); err != nil {
			return err
		}
		return Protection(ctx, reader, o.CertDir)
	}
	if err := (&controller.ApplicationReconciler{Client: mgr.GetClient(), Reader: mgr.GetAPIReader(), Protected: protected}).SetupWithManager(mgr); err != nil {
		return nil, err
	}
	if err := mgr.AddHealthzCheck("process", healthz.Ping); err != nil {
		return nil, err
	}
	if err := mgr.AddReadyzCheck("protected", func(req *http.Request) error {
		ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
		defer cancel()
		return protected(ctx)
	}); err != nil {
		return nil, err
	}
	return mgr, nil
}
