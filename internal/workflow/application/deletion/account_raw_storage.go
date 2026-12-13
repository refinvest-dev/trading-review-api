package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessInternalRawObject handles one retained original within the Account's
// primary phase, with storage I/O between transactions.
func (w *AccountWorker) ProcessInternalRawObject(
	ctx context.Context, lease accountdelete.Lease, purge bookdelete.PurgeRawObject,
) (bookdelete.CopyResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhasePurgingPrimary || purge == nil {
		return bookdelete.CopyNoWork, accountdelete.ErrInvalidArgument
	}

	var plan bookdelete.RawObjectPlan
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		plan, err = record.PlanInternalRawObject(ctx, lease)
		return err
	})
	if err != nil || plan.Target.ArtifactID == 0 {
		return bookdelete.CopyNoWork, err
	}

	result := bookdelete.CopyPending
	if plan.Ready {
		call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
		defer cancel()
		if err := call.Err(); err != nil {
			return bookdelete.CopyNoWork, err
		}
		result, err = purge(call, plan.Target)
		cancel()
		if ctx.Err() != nil {
			return bookdelete.CopyNoWork, ctx.Err()
		}
		if err != nil {
			return bookdelete.CopyNoWork, err
		}
		if result != bookdelete.CopyPending && result != bookdelete.CopyAbsent {
			return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
		}
	}

	err = w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		return record.FinishInternalRawObject(ctx, lease, plan.Target, result)
	})
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	return result, nil
}

// VerifyInternalRawStorage aggregates internal Object and key absence with
// the exact retained evidence of independently deleted Books.
func (w *AccountWorker) VerifyInternalRawStorage(ctx context.Context, lease accountdelete.Lease) (bookdelete.RawStorageResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhasePurgingPrimary {
		return bookdelete.RawStoragePending, accountdelete.ErrInvalidArgument
	}
	var result bookdelete.RawStorageResult
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		var err error
		result, err = p.VerifyInternalRawStorage(ctx, lease, p.VerifyEmptyAccountAnalysis, p.verifyCompletedBook)
		return err
	})
	if err != nil {
		return bookdelete.RawStoragePending, err
	}
	return result, nil
}
