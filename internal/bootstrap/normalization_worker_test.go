package bootstrap

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestNormalizationWorkerDrainsTheRunningTickAndClaimsNoMore(t *testing.T) {
	for name, finishes := range map[string]bool{"finishes in the drain budget": true, "canceled after it": false} {
		t.Run(name, func(t *testing.T) {
			started, release := make(chan struct{}, 8), make(chan struct{})
			canceled := make(chan bool, 8)
			job := &normalizationJob{name: "job", timeout: time.Minute}
			job.tick = func(ctx context.Context) (bool, error) {
				started <- struct{}{}
				select {
				case <-release:
					canceled <- ctx.Err() != nil
				case <-ctx.Done():
					canceled <- true
				}
				return true, nil
			}
			worker := &normalizationWorker{jobs: []*normalizationJob{job}, interval: time.Millisecond, drain: 2 * time.Second}
			if !finishes {
				worker.drain = 20 * time.Millisecond
			}

			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			done := worker.start(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)))
			<-started
			stop()
			if finishes {
				// The stop signal must not reach the running tick.
				select {
				case <-canceled:
					t.Fatal("the tick was interrupted by the stop signal")
				case <-time.After(50 * time.Millisecond):
				}
				close(release)
			}

			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the loop did not join")
			}
			if got := <-canceled; got == finishes {
				t.Fatal("canceled =", got)
			}
			if len(started) != 0 {
				t.Fatal("claimed again after the stop")
			}
		})
	}
}
