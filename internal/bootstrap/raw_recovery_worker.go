package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var errRawRecoveryUndrained = errors.New("raw upload recovery did not join")

type rawRecoveryWorker struct {
	settings config.RawRecovery
	recover  importartifact.RecoverCandidates
	close    func() error
	ready    atomic.Bool
}

func prepareRawRecoveryWorker(ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.RawRecovery) (*rawRecoveryWorker, error) {
	record, err := tradingrecord.New(pool)
	if err != nil {
		return nil, err
	}
	recover, closeFiles, err := record.PrepareRawUploadRecovery(ctx, runner, settings.Root, settings.StorageID)
	if err != nil {
		return nil, err
	}
	return &rawRecoveryWorker{settings: settings, recover: recover, close: closeFiles}, nil
}

func (w *rawRecoveryWorker) start(ctx context.Context, logger *slog.Logger) <-chan struct{} {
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

			batch, cancel := context.WithTimeout(ctx, w.settings.BatchTimeout)
			completed, err := w.recover(batch, w.settings.BatchSize)
			if err == nil {
				err = batch.Err()
			}
			cancel()
			if ctx.Err() != nil {
				return
			}

			w.ready.Store(err == nil)
			if err != nil {
				code := "batch_failed"
				if errors.Is(err, context.DeadlineExceeded) {
					code = "batch_deadline"
				}
				logger.Warn("raw_recovery_batch", "code", code, "completed", completed)
			} else if completed > 0 {
				logger.Info("raw_recovery_batch", "code", "completed", "completed", completed)
			}
			timer.Reset(w.settings.Interval)
		}
	}()
	return done
}

func joinRawRecovery(done <-chan struct{}, timeout time.Duration) error {
	if done == nil {
		return nil
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-done:
		return nil
	case <-timer.C:
		return errRawRecoveryUndrained
	}
}
