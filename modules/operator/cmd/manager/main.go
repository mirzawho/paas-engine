package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"slices"
	"time"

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
	ctx, cancel, observed := shutdownContext(ctrl.SetupSignalHandler())
	defer cancel()
	if err := mgr.Start(ctx); err != nil {
		return finishAfterShutdown(func() { log.Error(err, "manager stopped with error") }, 1)
	}
	return finishAfterShutdown(func() {
		select {
		case at := <-observed:
			log.Info("manager stopped after cancellation", "signalUnixMicros", at)
		default:
			log.Info("manager stopped after cancellation")
		}
	}, 0)
}

// At process exit the final log is best effort. A stuck sink must not hold
// the process open beyond the manager's shutdown and Pod grace periods.
func finishAfterShutdown(write func(), code int) int {
	done := make(chan struct{})
	go func() { defer close(done); write() }()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
	return code
}

// Capture the signal boundary without waiting on a log sink. The buffered
// timestamp is consumed only after the manager finishes shutting down.
func shutdownContext(signal context.Context) (context.Context, context.CancelFunc, <-chan int64) {
	ctx, cancel := context.WithCancel(context.Background())
	observed := make(chan int64, 1)
	go func() {
		select {
		case <-signal.Done():
			observed <- time.Now().UnixMicro()
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel, observed
}
