package main

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"slices"

	"github.com/mirzawho/paas-engine/modules/operator/internal/buildinfo"
	"github.com/mirzawho/paas-engine/modules/operator/internal/config"
	operatormanager "github.com/mirzawho/paas-engine/modules/operator/internal/manager"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

func main() { os.Exit(run()) }

func run() int {
	ctrl.SetLogger(zap.New(zap.UseDevMode(false), zap.WriteTo(os.Stdout)))
	log := ctrl.Log.WithName("startup")
	if slices.Equal(os.Args[1:], []string{"--version"}) {
		if err := json.NewEncoder(os.Stdout).Encode(buildinfo.Current()); err != nil {
			return 1
		}
		return 0
	}
	o, err := config.ParseOptions(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		log.Error(err, "invalid options")
		return 1
	}
	cfg, err := ctrl.GetConfig()
	if err != nil {
		log.Error(err, "Kubernetes configuration unavailable")
		return 1
	}
	mgr, err := operatormanager.New(cfg, o)
	if err != nil {
		log.Error(err, "manager setup failed")
		return 1
	}
	log.Info("starting manager", "build", buildinfo.Current(), "healthAddress", o.HealthAddress, "admissionHost", o.AdmissionHost, "admissionPort", o.AdmissionPort, "leaderElection", o.LeaderElection)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		log.Error(err, "manager stopped with error")
		return 1
	}
	log.Info("manager stopped after cancellation")
	return 0
}
