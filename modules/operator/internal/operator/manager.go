package operator

import (
	"errors"
	"fmt"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	applicationadmission "github.com/mirzawho/paas-engine/modules/operator/internal/admission"
	applicationcontroller "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	ctrladmission "sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func NewManager(kubeConfig *rest.Config, config Config) (manager.Manager, error) {
	if kubeConfig == nil {
		return nil, errors.New("Kubernetes client configuration is required")
	}
	if err := NormalizeNetworkConfig(&config); err != nil {
		return nil, err
	}
	if config.AllNamespaces && config.Namespaces != nil {
		return nil, errors.New("all-namespaces and namespaces are mutually exclusive")
	}
	if !config.AllNamespaces && len(config.Namespaces) == 0 {
		return nil, errors.New("explicit namespace scope is required")
	}
	var namespaces map[string]cache.Config
	if !config.AllNamespaces {
		namespaces = make(map[string]cache.Config)
		for _, name := range config.Namespaces {
			if name == "" || len(validation.IsDNS1123Label(name)) != 0 {
				return nil, errors.New("namespace scope contains an invalid namespace name")
			}
			namespaces[name] = cache.Config{}
		}
	}
	if config.IngressClassName == "" || len(validation.IsDNS1123Subdomain(config.IngressClassName)) != 0 {
		return nil, errors.New("a valid ingress class name is required")
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			return nil, fmt.Errorf("register Operator API scheme: %w", err)
		}
	}
	server := webhook.NewServer(webhook.Options{Port: config.WebhookPort, CertDir: config.CertDir})
	operator, err := manager.New(kubeConfig, manager.Options{
		Scheme:                 scheme,
		Cache:                  cache.Options{DefaultNamespaces: namespaces},
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: config.HealthAddress,
		WebhookServer:          server,
	})
	if err != nil {
		return nil, fmt.Errorf("create Operator Manager: %w", err)
	}
	operator.GetWebhookServer().Register("/validate-application", &ctrladmission.Webhook{Handler: &applicationadmission.Handler{}})
	if err := operator.AddHealthzCheck("health", healthz.Ping); err != nil {
		return nil, fmt.Errorf("register Operator health check: %w", err)
	}
	if err := operator.AddReadyzCheck("admission", server.StartedChecker()); err != nil {
		return nil, fmt.Errorf("register Operator readiness check: %w", err)
	}
	reconciler := &applicationcontroller.Reconciler{
		Client: operator.GetClient(), APIReader: operator.GetAPIReader(),
		Scheme: scheme, IngressClassName: config.IngressClassName, ControllerName: config.ControllerName,
		NetworkMode: config.NetworkMode, TraefikHTTPEntrypoint: config.TraefikHTTPEntrypoint, TraefikHTTPSEntrypoint: config.TraefikHTTPSEntrypoint, TraefikCertificateResolver: config.TraefikCertificateResolver,
	}
	if err := reconciler.SetupWithManager(operator); err != nil {
		return nil, fmt.Errorf("register Application controller: %w", err)
	}
	return operator, nil
}
