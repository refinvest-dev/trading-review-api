package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BeginPrimaryPurge returns nil when the cancellation checkpoints are pending.
// A successful entry retains the current token and expiry under the new version.
func (w *AccountWorker) BeginPrimaryPurge(ctx context.Context, lease accountdelete.Lease) (*accountdelete.Lease, error) {
	if !validAccountLease(lease) ||
		(lease.Phase != accountdelete.PhaseCancellingJobs && lease.Phase != accountdelete.PhasePurgingPrimary) {
		return nil, accountdelete.ErrInvalidArgument
	}

	var started *accountdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		started, err = record.BeginPrimaryPurge(ctx, lease)
		return err
	})
	if err != nil {
		return nil, err
	}
	return started, nil
}

// PurgePrimary verifies the Account's primary-data obligations in one
// transaction across Record and Analysis.
func (w *AccountWorker) PurgePrimary(ctx context.Context, lease accountdelete.Lease) (bookdelete.PrimaryPurgeResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhasePurgingPrimary {
		return bookdelete.PrimaryPurgeUnconfirmed, accountdelete.ErrInvalidArgument
	}

	var result bookdelete.PrimaryPurgeResult
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		var err error
		result, err = p.PurgePrimary(ctx, lease, p.VerifyEmptyAccountAnalysis, p.verifyCompletedBook)
		return err
	})
	if err != nil {
		return bookdelete.PrimaryPurgeUnconfirmed, err
	}
	return result, nil
}

// PurgeInternalBookPrimary removes the Account's captured internal Book data
// and yields the lease when the per-Book DB proofs commit.
func (w *AccountWorker) PurgeInternalBookPrimary(ctx context.Context, lease accountdelete.Lease) (bookdelete.PrimaryPurgeResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhasePurgingPrimary {
		return bookdelete.PrimaryPurgeUnconfirmed, accountdelete.ErrInvalidArgument
	}

	var result bookdelete.PrimaryPurgeResult
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		var err error
		result, err = p.PurgeInternalBookPrimary(ctx, lease, p.VerifyEmptyAccountAnalysis)
		return err
	})
	if err != nil {
		return bookdelete.PrimaryPurgeUnconfirmed, err
	}
	return result, nil
}
