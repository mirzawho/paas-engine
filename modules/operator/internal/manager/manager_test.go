package manager

import (
	"context"
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	toolscache "k8s.io/client-go/tools/cache"
)

func TestWatchReconnect(t *testing.T) {
	state := &watchState{}
	unavailable := false
	source := &toolscache.ListWatch{
		WatchFuncWithContext: func(context.Context, metav1.ListOptions) (watch.Interface, error) {
			if unavailable {
				return nil, errors.New("watch denied")
			}
			return watch.NewFake(), nil
		},
	}
	// Exercise the same delegated watch function as the informer without
	// replacing its reconnect loop or introducing a second watch.
	observed := state.observe(source, &state.controls)
	for _, unavailableNow := range []bool{false, true, false} {
		unavailable = unavailableNow
		w, err := observed.WatchWithContext(t.Context(), metav1.ListOptions{})
		if w != nil {
			w.Stop()
		}
		if (err != nil) != unavailableNow || state.controls.Load() == unavailableNow {
			t.Fatal("watch result not reflected")
		}
	}
}
