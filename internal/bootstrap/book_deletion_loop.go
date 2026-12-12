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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

type bookDeletionLoop struct {
	tick     func(context.Context, time.Duration) error
	close    func()
	interval time.Duration
	timeout  time.Duration
	lease    time.Duration
	ready    atomic.Bool
}

func prepareBookDeletionLoop(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.BookDeletion,
) (*bookDeletionLoop, error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, err
	}
	roots, err := readBookComputeRoots(settings.ComputeCAFile)
	if err != nil {
		return nil, err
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

	normalization, closeEffect, err := tradingrecord.PrepareNormalizationDeletion(tradingrecord.NormalizationDeletionOptions{
		Origin: settings.ComputeOrigin, RootCAs: roots, Timeout: settings.ComputeTimeout,
		Credential: func(context.Context) (string, error) { return settings.ComputeKey, nil },
	})
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeEffect)
	run, closeEffect, err := tradingrecord.PrepareRunCopyPurge(settings.CoreWorkspaceRoot)
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeEffect)
	session, closeEffect, err := tradingrecord.PrepareSessionCopyPurge(settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeEffect)
	artifact, closeEffect, err := tradingrecord.PrepareArtifactCopyPurge(settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeEffect)
	legacy, closeEffect, err := tradingrecord.PrepareLegacyCopyPurge(tradingrecord.LegacyCopyOptions{
		RevisionArtifactRoot: settings.RevisionRoot, CoreWorkspaceRoot: settings.CoreWorkspaceRoot,
		CoreResultTempRoots: settings.CoreResultTempRoots,
	})
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeEffect)
	object, closeEffect, err := tradingrecord.PrepareRawObjectPurge(settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeEffect)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cycle := deletion.NewBookCycle(worker, deletion.BookEffects{
		Normalization: normalization, RunCopy: run, SessionCopy: session,
		ArtifactCopy: artifact, LegacyCopy: legacy, RawObject: object,
	})
	prepared = true
	return &bookDeletionLoop{
		tick: cycle.Tick, close: closeEffects,
		interval: settings.PollInterval, timeout: settings.TickTimeout, lease: settings.Lease,
	}, nil
}

func readBookComputeRoots(path string) (*x509.CertPool, error) {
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

func (w *bookDeletionLoop) start(ctx context.Context, logger *slog.Logger) <-chan struct{} {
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

func (w *bookDeletionLoop) observe(logger *slog.Logger, err error) {
	var failure *bookdelete.ExecutionFailure
	switch {
	case err == nil, errors.Is(err, bookdelete.ErrLeaseLost):
		w.ready.Store(true)
	case errors.As(err, &failure):
		w.ready.Store(true)
		logger.Warn("book_deletion_tick", "code", "execution_failure_recorded", "terminal", failure.Decision.Terminal)
	default:
		w.ready.Store(false)
		code := "tick_failed"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "tick_deadline"
		} else if errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
			code = "commit_unknown"
		}
		logger.Warn("book_deletion_tick", "code", code)
	}
}
