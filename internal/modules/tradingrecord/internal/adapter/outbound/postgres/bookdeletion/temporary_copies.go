package bookdeletion

import (
	"context"
	"math"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) VerifyTemporaryCopies(ctx context.Context, lease bookdelete.Lease) (bookdelete.TemporaryCopiesResult, error) {
	const pending = bookdelete.TemporaryCopiesPending
	if err := s.requireReadCommitted(ctx); err != nil {
		return pending, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return pending, unavailable(err)
	}
	parentID, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return pending, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return pending, err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return pending, err
	}

	var valid, ready bool
	var lastProof time.Time
	var checkpoint *time.Time
	err = s.scope.Scan(ctx, s.pool, temporaryCopiesEvidence,
		[]any{lease.RequestID, int64(parentID), lease.BookID, lease.OwnerID}, &valid, &ready, &lastProof, &checkpoint)
	if err != nil {
		return pending, unavailable(err)
	}
	if !valid {
		return pending, bookdelete.ErrIntegrity
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return pending, err
	}
	if checkpoint != nil {
		if !ready || checkpoint.Before(lastProof) {
			return pending, bookdelete.ErrIntegrity
		}
		return bookdelete.TemporaryCopiesAlreadyRecorded, nil
	}
	if !ready {
		return pending, nil
	}
	if lease.Version == math.MaxInt64 {
		return pending, bookdelete.ErrIntegrity
	}

	at, err := s.finishCancellationLease(ctx, lease, 0)
	if err != nil {
		return pending, err
	}
	if at.Before(lastProof) {
		return pending, bookdelete.ErrIntegrity
	}
	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,'TEMPORARY_COPIES',$2)`, lease.RequestID, at)
	if err != nil {
		return pending, unavailable(err)
	}
	if inserted != 1 {
		return pending, bookdelete.ErrIntegrity
	}
	return bookdelete.TemporaryCopiesRecorded, nil
}
