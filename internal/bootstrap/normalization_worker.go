package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// normalizationBatch bounds the claims of one job before it waits again.
const normalizationBatch = 20

// normalizationWorker runs one loop per job, so a long result transfer does not delay a poll or an
// acknowledgement past its lease.
type normalizationWorker struct {
	jobs     []*normalizationJob
	closes   []func()
	interval time.Duration
	drain    time.Duration
}

type normalizationJob struct {
	name string
	tick func(context.Context) (bool, error)
	// timeout is the lease of the claim the tick takes.
	timeout time.Duration
	healthy atomic.Bool
}

func prepareNormalizationWorker(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.NormalizationWorker,
	drain time.Duration,
) (*normalizationWorker, error) {
	roots, err := readDeletionComputeRoots(settings.ComputeCAFile)
	if err != nil {
		return nil, err
	}
	key, err := readImportUploadKey(settings.KeyFile, settings.KeyVersion)
	if err != nil {
		return nil, err
	}
	secret, err := readSecretFile(settings.GrantSecretFile)
	if err != nil {
		return nil, err
	}
	defer clear(secret)
	record, err := tradingrecord.New(pool)
	if err != nil {
		return nil, err
	}

	w := &normalizationWorker{interval: settings.Interval, drain: drain}
	prepared := false
	defer func() {
		if !prepared {
			w.close()
		}
	}()
	add := func(name string, timeout time.Duration, tick func(context.Context) (bool, error), close func()) {
		w.jobs = append(w.jobs, &normalizationJob{name: name, tick: tick, timeout: timeout})
		w.closes = append(w.closes, close)
	}
	credential := func(context.Context) (string, error) { return settings.ComputeKey, nil }

	grants, err := record.NewArtifactGrants(runner, tradingrecord.ArtifactGrantOptions{
		Root: settings.RawRoot, StorageID: settings.StorageID, MaxConcurrent: 1, UnwrapDEK: key.unwrap,
		TokenSecret: secret, BaseURL: settings.GrantBaseURL, RequestTimeout: settings.RequestTimeout,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, func() { _ = grants.Close() })

	dispatcher, err := record.NewNormalizationDispatcher(runner, tradingrecord.NormalizationDispatchOptions{
		Grants: grants.Issue, ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.Lease,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_dispatch", settings.Lease, dispatcher.Tick, dispatcher.Close)
	poller, err := record.NewNormalizationPoller(runner, tradingrecord.NormalizationPollOptions{
		Grants: grants.Issue, ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.Lease, Interval: settings.PollInterval,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_poll", settings.Lease, poller.Tick, poller.Close)
	receiver, err := record.NewNormalizationReceiver(runner, tradingrecord.NormalizationResultOptions{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.ResultLease, WorkspaceRoot: settings.WorkspaceRoot,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_result", settings.ResultLease, receiver.Tick, receiver.Close)
	acknowledger, err := record.NewNormalizationAcknowledger(tradingrecord.NormalizationAckOptions{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.Lease,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_ack", settings.Lease, acknowledger.Tick, acknowledger.Close)
	cleaner, err := record.NewNormalizationCleaner(settings.WorkspaceRoot)
	if err != nil {
		return nil, err
	}
	add("normalization_cleanup", settings.Lease, cleaner.Tick, cleaner.Close)

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared = true
	return w, nil
}

// ready reports that the latest tick of every job succeeded.
func (w *normalizationWorker) ready() bool {
	for _, job := range w.jobs {
		if !job.healthy.Load() {
			return false
		}
	}
	return len(w.jobs) > 0
}

func (w *normalizationWorker) close() {
	for i := len(w.closes) - 1; i >= 0; i-- {
		w.closes[i]()
	}
	w.closes = nil
}

// start stops claiming when ctx ends. Running ticks keep their own context for the drain budget and are then
// canceled; a canceled tick records nothing and its lease expires. The channel closes after every loop joined.
func (w *normalizationWorker) start(ctx context.Context, logger *slog.Logger) <-chan struct{} {
	operations, cancel := context.WithCancel(context.WithoutCancel(ctx))
	var loops sync.WaitGroup
	for _, job := range w.jobs {
		loops.Go(func() { w.run(ctx, operations, job, logger) })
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

func (w *normalizationWorker) run(stop, operations context.Context, job *normalizationJob, logger *slog.Logger) {
	defer job.healthy.Store(false)
	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-stop.Done():
			return
		case <-timer.C:
		}

		for range normalizationBatch {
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
			}
			if err != nil || !handled {
				break
			}
		}
		timer.Reset(w.interval)
	}
}
