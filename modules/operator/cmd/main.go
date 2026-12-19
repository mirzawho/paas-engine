package main

import (
	"errors"
	"os"

	"github.com/mirzawho/paas-engine/modules/operator/internal/bootstrap"
	"github.com/mirzawho/paas-engine/modules/operator/internal/operator"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

func main() {
	ctrl.SetLogger(zap.New())
	if err := run(); err != nil {
		ctrl.Log.WithName("startup").Error(err, "Operator failed")
		os.Exit(1)
	}
}

func run() error {
	config, err := operator.ParseConfig(os.Args[1:])
	if err != nil {
		return err
	}
	var identity bootstrap.Identity
	if config.BootstrapOnly {
		identity, err = bootstrap.IdentityFromEnvironment(os.LookupEnv)
		if err != nil {
			return err
		}
	}
	kubeConfig, err := rest.InClusterConfig()
	if err != nil {
		return errors.New("in-cluster Kubernetes configuration is unavailable")
	}
	ctx := ctrl.SetupSignalHandler()
	if config.BootstrapOnly {
		scheme := runtime.NewScheme()
		for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, admissionv1.AddToScheme} {
			if err := add(scheme); err != nil {
				return errors.New("register bootstrap APIs failed")
			}
		}
		kube, err := client.New(kubeConfig, client.Options{Scheme: scheme})
		if err != nil {
			return errors.New("create bootstrap Kubernetes client failed")
		}
		return bootstrap.RunWithIdentity(ctx, kube, config.Namespaces, identity)
	}
	manager, err := operator.NewManager(kubeConfig, config)
	if err != nil {
		return errors.New("initialize Operator Manager failed")
	}
	if err := manager.Start(ctx); err != nil {
		return errors.New("Operator Manager stopped with an error")
	}
	return nil
}
