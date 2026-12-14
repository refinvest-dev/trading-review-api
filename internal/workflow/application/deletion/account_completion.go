package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

// BeginObjectPurge advances after PRIMARY_DATA and retains the current token.
// A nil result without error leaves a live Account awaiting its primary purge.
func (w *AccountWorker) BeginObjectPurge(ctx context.Context, lease accountdelete.Lease) (*accountdelete.Lease, error) {
	if !validAccountLease(lease) ||
		(lease.Phase != accountdelete.PhasePurgingPrimary && lease.Phase != accountdelete.PhasePurgingObjects) {
		return nil, accountdelete.ErrInvalidArgument
	}

	var started *accountdelete.Lease
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		var err error
		started, err = p.BeginObjectPurge(ctx, lease, p.VerifyEmptyAccountAnalysis, p.verifyCompletedBook)
		return err
	})
	if err != nil {
		return nil, err
	}
	return started, nil
}

// Complete confirms the retained checklist before finalizing the Account request.
func (w *AccountWorker) Complete(ctx context.Context, lease accountdelete.Lease) (bool, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhasePurgingObjects {
		return false, accountdelete.ErrInvalidArgument
	}

	var completed bool
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		var err error
		completed, err = p.Complete(ctx, lease, p.VerifyEmptyAccountAnalysis, p.verifyCompletedBook)
		return err
	})
	if err != nil {
		return false, err
	}
	return completed, nil
}
