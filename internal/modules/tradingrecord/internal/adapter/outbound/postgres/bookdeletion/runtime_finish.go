package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) FinishNormalization(
	ctx context.Context, lease bookdelete.Lease, target bookdelete.NormalizationTarget, result bookdelete.NormalizationResult,
) error {
	if !result.Valid() || lease.Version == math.MaxInt64 {
		return bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return err
	}

	parentID, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return err
	}

	targets, err := s.loadNormalizationTargets(ctx, lease, parentID, 1)
	if err != nil {
		return err
	}
	if len(targets) == 0 || targets[0] != target {
		return bookdelete.ErrIntegrity
	}

	checkedAt, err := s.finishCancellationLease(ctx, lease, result.RetryAfter)
	if err != nil || result.VerifiedAbsentAt.IsZero() {
		return err
	}

	// Use the local confirmation time. Compute may replay an older valid
	// absence timestamp for the same Run and newly correlated request.
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_runtime_tasks SET verified_at=$5
WHERE request_id=$1 AND run_id=$2::text::uuid AND session_id=$3 AND deletion_generation=$4 AND verified_at IS NULL`,
		lease.RequestID, target.RunID, target.SessionID, target.SourceDeletionGeneration, checkedAt)
	if err != nil {
		return unavailable(err)
	}
	if updated == 0 {
		return bookdelete.ErrIntegrity
	}
	return nil
}

func (s *Store) finishCancellationLease(ctx context.Context, lease bookdelete.Lease, delay time.Duration) (time.Time, error) {
	var checkedAt time.Time
	args := append(bookLeaseArguments(lease), int64(delay/time.Second))
	err := s.scope.Scan(ctx, s.pool, s.kind.finishCancellation, args, &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
			return time.Time{}, err
		}
		return time.Time{}, bookdelete.ErrIntegrity
	}
	if err != nil {
		return time.Time{}, unavailable(err)
	}
	return checkedAt, nil
}
