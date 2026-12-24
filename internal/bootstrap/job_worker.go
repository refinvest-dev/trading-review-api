package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// jobBatch bounds the claims of one job before it waits again.
const jobBatch = 20

// jobWorker runs one loop per job, so a long step of one does not delay another past its lease.
type jobWorker struct {
	// name is the Worker mode in the codes that report this Worker.
	name   string
	jobs   []*workerJob
	closes []func()
	drain  time.Duration
}

type workerJob struct {
	name string
	// tick takes at most one claim; handled is false when nothing was due.
	tick func(context.Context) (handled bool, err error)
	// timeout is the lease of the claim the tick takes.
	timeout time.Duration
	// interval is the wait after a round. retry replaces it after a failed round when it is set.
	interval time.Duration
	retry    time.Duration
	healthy  atomic.Bool
}

// ready reports that the latest tick of every job succeeded.
func (w *jobWorker) ready() bool {
	for _, job := range w.jobs {
		if !job.healthy.Load() {
			return false
		}
	}
	return len(w.jobs) > 0
}

// close releases what the jobs borrow, in the reverse of the order it was composed.
func (w *jobWorker) close() {
	for i := len(w.closes) - 1; i >= 0; i-- {
		w.closes[i]()
	}
	w.closes = nil
}

// start stops claiming when ctx ends. Running ticks keep their own context for the drain budget and are then
// canceled; a canceled tick records nothing and its lease expires. The channel closes after every loop joined.
func (w *jobWorker) start(ctx context.Context, logger *slog.Logger) <-chan struct{} {
	operations, cancel := context.WithCancel(context.WithoutCancel(ctx))
	var loops sync.WaitGroup
	for _, job := range w.jobs {
		loops.Go(func() { job.run(ctx, operations, logger) })
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		loops.Wait()
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()

		select {
		case <-finished:
			return
		case <-ctx.Done():
		}
		drain := time.NewTimer(w.drain)
		defer drain.Stop()
		select {
		case <-finished:
			return
		case <-drain.C:
			cancel()
		}
		<-finished
	}()
	return done
}

func (job *workerJob) run(stop, operations context.Context, logger *slog.Logger) {
	defer job.healthy.Store(false)
	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-stop.Done():
			return
		case <-timer.C:
		}

		wait := job.interval
		for range jobBatch {
			if stop.Err() != nil {
				return
			}
			call, cancel := context.WithTimeout(operations, job.timeout)
			handled, err := job.tick(call)
			cancel()
			if stop.Err() != nil {
				return
			}

			job.healthy.Store(err == nil)
			if err != nil {
				code := "tick_failed"
				if errors.Is(err, context.DeadlineExceeded) {
					code = "tick_deadline"
				}
				logger.Warn(job.name+"_tick", "code", code)
				if job.retry > 0 {
					wait = job.retry
				}
			}
			if err != nil || !handled {
				break
			}
		}
		timer.Reset(wait)
	}
}
