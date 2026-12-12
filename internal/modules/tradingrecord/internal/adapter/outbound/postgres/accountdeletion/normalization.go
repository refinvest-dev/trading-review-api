package accountdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s Store) planInternalNormalization(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook,
) (accountdelete.InternalNormalizationPlan, error) {
	var plan accountdelete.InternalNormalizationPlan
	if err := s.lockInternalBookExecution(ctx, lease, book); err != nil {
		return plan, err
	}

	target, err := s.loadInternalNormalization(ctx, lease, book.ID)
	if err != nil {
		return plan, err
	}
	until, err := s.executionWindow(ctx, lease)
	if err != nil {
		return plan, err
	}

	return accountdelete.InternalNormalizationPlan{Target: target, ExecuteBefore: until}, nil
}

func (s Store) finishInternalNormalization(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook,
	target bookdelete.NormalizationTarget, result bookdelete.NormalizationResult,
) error {
	if !result.Valid() {
		return bookdelete.ErrNormalizationReceipt
	}
	if err := s.lockInternalBookExecution(ctx, lease, book); err != nil {
		return err
	}

	current, err := s.loadInternalNormalization(ctx, lease, book.ID)
	if err != nil {
		return err
	}
	if current == nil || *current != target {
		return accountdelete.ErrIntegrity
	}

	var checkedAt time.Time
	args := append(accountLeaseIdentity(lease), result.RetryAfter.Milliseconds())
	err = s.scope.Scan(ctx, s.pool, yieldNormalizationLease, args, &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = s.executionWindow(ctx, lease)
		if err == nil {
			err = accountdelete.ErrLeaseLost
		}
		return err
	}
	if err != nil {
		return unavailable(err)
	}
	if result.VerifiedAbsentAt.IsZero() {
		return nil
	}

	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_runtime_tasks SET verified_at=$6
WHERE request_id=$1 AND run_id=$2::text::uuid AND session_id=$3 AND deletion_generation=$4
    AND current_deletion_generation=$5 AND verified_at IS NULL`,
		lease.RequestID, target.RunID, target.SessionID, target.SourceDeletionGeneration, lease.Generation, checkedAt)
	if err != nil {
		return unavailable(err)
	}
	if updated == 0 {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func (s Store) lockInternalBookExecution(ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook) error {
	if lease.Phase != accountdelete.PhaseCancellingJobs || lease.Version == math.MaxInt64 {
		return accountdelete.ErrInvalidArgument
	}
	if err := s.lockAccountRoot(ctx, lease); err != nil {
		return err
	}

	var id int64
	err := s.scope.Scan(ctx, s.pool, lockInternalBook,
		[]any{lease.RequestID, lease.AccountID, book.ID, lease.OwnerID, book.Generation}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.ErrExecutionControl
	}
	if err != nil {
		return unavailable(err)
	}
	current, err := s.lockAccountRequest(ctx, lease)
	if err != nil {
		return err
	}
	if current.Version != lease.Version || current.Phase != lease.Phase {
		return accountdelete.ErrLeaseLost
	}

	_, err = s.executionWindow(ctx, lease)
	return err
}

func (s Store) loadInternalNormalization(
	ctx context.Context, lease accountdelete.Lease, bookID int64,
) (*bookdelete.NormalizationTarget, error) {
	var valid bool
	var target bookdelete.NormalizationTarget
	err := s.scope.Scan(ctx, s.pool, internalNormalization,
		[]any{lease.RequestID, lease.AccountID, bookID, lease.OwnerID, lease.Generation},
		&valid, &target.RunID, &target.SessionID, &target.SourceDeletionGeneration)
	if err != nil {
		return nil, unavailable(err)
	}
	if !valid {
		return nil, accountdelete.ErrIntegrity
	}
	if target.RunID == "" {
		return nil, nil
	}

	return &target, nil
}
