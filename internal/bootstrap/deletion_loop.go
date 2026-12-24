package bootstrap

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	analysisdeletion "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

type deletionLoop struct {
	name     string
	tick     func(context.Context, time.Duration) error
	close    func()
	interval time.Duration
	timeout  time.Duration
	lease    time.Duration
	ready    atomic.Bool
}

func prepareBookDeletionLoop(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.DeletionWorker,
) (*deletionLoop, error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, err
	}
	effects, closeEffects, err := prepareDeletionEffects(ctx, settings)
	if err != nil {
		return nil, err
	}
	return newDeletionLoop("book_deletion", settings, deletion.NewBookCycle(worker, effects).Tick, closeEffects), nil
}

func prepareSessionDeletionLoop(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.DeletionWorker,
) (*deletionLoop, error) {
	worker, err := NewSessionDeletionWorker(pool, runner)
	if err != nil {
		return nil, err
	}
	effects, closeEffects, err := prepareDeletionEffects(ctx, settings)
	if err != nil {
		return nil, err
	}
	return newDeletionLoop("import_session_deletion", settings, deletion.NewBookCycle(worker, effects).Tick, closeEffects), nil
}

func prepareAccountDeletionLoop(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.DeletionWorker,
) (*deletionLoop, error) {
	worker, err := NewAccountDeletionWorker(pool, runner)
	if err != nil {
		return nil, err
	}
	effects, closeEffects, err := prepareDeletionEffects(ctx, settings)
	if err != nil {
		return nil, err
	}
	return newDeletionLoop("account_deletion", settings, deletion.NewAccountCycle(worker, effects).Tick, closeEffects), nil
}

func newDeletionLoop(name string, settings config.DeletionWorker, tick func(context.Context, time.Duration) error, closeEffects func()) *deletionLoop {
	return &deletionLoop{
		name: name, tick: tick, close: closeEffects,
		interval: settings.PollInterval, timeout: settings.TickTimeout, lease: settings.Lease,
	}
}

func prepareDeletionEffects(ctx context.Context, settings config.DeletionWorker) (deletion.CleanupEffects, func(), error) {
	var effects deletion.CleanupEffects
	roots, err := readDeletionComputeRoots(settings.ComputeCAFile)
	if err != nil {
		return effects, nil, err
	}

	var closes []func()
	closeEffects := func() {
		for i := len(closes) - 1; i >= 0; i-- {
			closes[i]()
		}
	}
	prepared := false
	defer func() {
		if !prepared {
			closeEffects()
		}
	}()

	normalization, closeEffect, err := recorddeletion.PrepareNormalizationPurge(recorddeletion.NormalizationOptions{
		Origin: settings.ComputeOrigin, RootCAs: roots, Timeout: settings.ComputeTimeout,
		Credential: func(context.Context) (string, error) { return settings.ComputeKey, nil },
	})
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	analytics, closeEffect, err := analysisdeletion.PrepareRuntimePurge(analysisdeletion.RuntimeOptions{
		Origin: settings.ComputeOrigin, RootCAs: roots, Timeout: settings.ComputeTimeout,
		Credential: func(context.Context) (string, error) { return settings.ComputeKey, nil },
	})
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	run, closeEffect, err := recorddeletion.PrepareRunCopyPurge(settings.CoreWorkspaceRoot)
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	session, closeEffect, err := recorddeletion.PrepareSessionCopyPurge(settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	artifact, closeEffect, err := recorddeletion.PrepareArtifactCopyPurge(settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	legacy, closeEffect, err := recorddeletion.PrepareLegacyCopyPurge(recorddeletion.LegacyCopyOptions{
		RevisionArtifactRoot: settings.RevisionRoot, AnalysisInputRoot: settings.AnalysisInputRoot,
		CoreWorkspaceRoot: settings.CoreWorkspaceRoot, CoreResultTempRoots: settings.CoreResultTempRoots,
	})
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	object, closeEffect, err := recorddeletion.PrepareRawObjectPurge(settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return effects, nil, err
	}
	closes = append(closes, closeEffect)
	if err := ctx.Err(); err != nil {
		return effects, nil, err
	}

	effects = deletion.CleanupEffects{
		Normalization: normalization, AnalysisRuntime: analytics, RunCopy: run, SessionCopy: session,
		ArtifactCopy: artifact, LegacyCopy: legacy, RawObject: object,
	}
	prepared = true
	return effects, closeEffects, nil
}

func readDeletionComputeRoots(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, bookdelete.ErrNormalizationConfig
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, bookdelete.ErrNormalizationConfig
	}
	defer file.Close()

	const maxBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	roots := x509.NewCertPool()
	if err != nil || len(data) > maxBytes || !roots.AppendCertsFromPEM(data) {
		return nil, bookdelete.ErrNormalizationConfig
	}

	return roots, nil
}

func (w *deletionLoop) start(ctx context.Context, logger *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer w.ready.Store(false)
		timer := time.NewTimer(0)
		defer timer.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if ctx.Err() != nil {
				return
			}

			call, cancel := context.WithTimeout(ctx, w.timeout)
			err := w.tick(call, w.lease)
			if err == nil {
				err = call.Err()
			}
			cancel()
			if ctx.Err() != nil {
				return
			}

			w.observe(logger, err)
			timer.Reset(w.interval)
		}
	}()
	return done
}

func (w *deletionLoop) observe(logger *slog.Logger, err error) {
	var failure *bookdelete.ExecutionFailure
	var rawFailure *artifactdelete.ExecutionFailure
	event := w.name + "_tick"
	switch {
	case err == nil, errors.Is(err, bookdelete.ErrLeaseLost), errors.Is(err, accountdelete.ErrLeaseLost),
		errors.Is(err, artifactdelete.ErrLeaseLost):
		w.ready.Store(true)
	case errors.As(err, &failure):
		w.ready.Store(true)
		logger.Warn(event, "code", "execution_failure_recorded", "terminal", failure.Decision.Terminal)
	case errors.As(err, &rawFailure):
		w.ready.Store(true)
		logger.Warn(event, "code", "execution_failure_recorded", "terminal", rawFailure.Terminal)
	case errors.Is(err, bookdelete.ErrAnalysisRuntimeConflict):
		// The request is stored as held. The Worker goes on with the others and an operator has to look at it,
		// so this is an alert.
		w.ready.Store(true)
		logger.Error(event, "code", "analysis_runtime_conflict")
	default:
		w.ready.Store(false)
		code := "tick_failed"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "tick_deadline"
		} else if errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) || errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
			errors.Is(err, artifactdelete.ErrLeaseOutcomeUnknown) {
			code = "commit_unknown"
		}
		logger.Warn(event, "code", code)
	}
}
