package accountdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

func (s Store) lockInternalBookExecution(ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook) error {
	if lease.Phase != accountdelete.PhaseCancellingJobs || lease.Version == math.MaxInt64 {
		return accountdelete.ErrInvalidArgument
	}
	if err := s.lockAccountRoot(ctx, lease); err != nil {
		return err
	}

	var id int64
	err := s.scope.Scan(ctx, s.pool, lockInternalBook,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID, book.ID, book.Generation}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.ErrExecutionControl
	}
	if err != nil {
		return unavailable(err)
	}
	return s.lockCancellationRequest(ctx, lease)
}

func (s Store) lockCancellationRequest(ctx context.Context, lease accountdelete.Lease) error {
	if lease.Phase != accountdelete.PhaseCancellingJobs || lease.Version == math.MaxInt64 {
		return accountdelete.ErrInvalidArgument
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

func (s Store) yieldCancellation(ctx context.Context, lease accountdelete.Lease, delay time.Duration) (time.Time, error) {
	var checkedAt time.Time
	args := append(accountLeaseIdentity(lease), delay.Milliseconds())
	err := s.scope.Scan(ctx, s.pool, yieldCancellationLease, args, &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = s.executionWindow(ctx, lease)
		if err == nil {
			err = accountdelete.ErrLeaseLost
		}
		return time.Time{}, err
	}
	if err != nil {
		return time.Time{}, unavailable(err)
	}
	return checkedAt, nil
}
