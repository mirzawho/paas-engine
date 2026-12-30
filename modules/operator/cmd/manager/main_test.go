package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mirzawho/paas-engine/modules/operator/internal/buildinfo"
)

func TestManagerVersion(t *testing.T) {
	if os.Getenv("TEST_MANAGER_VERSION") == "1" {
		os.Args = []string{"manager", "--version"}
		os.Exit(run())
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestManagerVersion$")
	cmd.Env = append(os.Environ(), "TEST_MANAGER_VERSION=1", "KUBECONFIG="+filepath.Join(t.TempDir(), "absent"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var info buildinfo.Identity
	if err := json.Unmarshal(out, &info); err != nil || info != buildinfo.Current() {
		t.Fatalf("invalid version output: %v", err)
	}
}

func TestShutdownDoesNotWaitForEvidenceConsumer(t *testing.T) {
	signal, stop := context.WithCancel(t.Context())
	ctx, cancel, observed := shutdownContext(signal)
	defer cancel()
	stop()
	// Do not drain the timestamp until shutdown has already started.
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("cancellation waited for an output consumer")
	}
	select {
	case timestamp := <-observed:
		if timestamp <= 0 {
			t.Fatal("missing signal timestamp")
		}
	default:
		t.Fatal("missing cancellation evidence")
	}
}

func TestShutdownExitWithBlockedOutput(t *testing.T) {
	blocked := make(chan struct{})
	defer close(blocked)
	writing := make(chan struct{})
	done := make(chan int, 1)
	go func() {
		done <- finishAfterShutdown(func() { close(writing); <-blocked }, 0)
	}()
	select {
	case <-writing:
	case <-time.After(time.Second):
		t.Fatal("shutdown log was not attempted")
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatal("unexpected exit status")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("process exit blocked by log sink")
	}
}

func TestManagerShutdownDeadline(t *testing.T) {
	signal, stop := context.WithCancel(t.Context())
	defer stop()
	started := make(chan struct{})
	blocked := make(chan struct{})
	defer close(blocked)
	done := make(chan int, 1)
	go func() {
		done <- runManager(signal, func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			// Simulate a runnable that is stuck in a synchronous output write.
			<-blocked
			return nil
		}, 10*time.Millisecond)
	}()
	<-started
	stop()
	select {
	case code := <-done:
		if code != 1 {
			t.Fatal("timed-out shutdown reported success")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("manager shutdown deadline was not enforced")
	}
}
