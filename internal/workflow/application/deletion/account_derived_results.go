package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

// VerifyInternalDerivedResults confirms retained DB and derived-copy evidence
// without advancing the Account phase.
func (w *AccountWorker) VerifyInternalDerivedResults(ctx context.Context, lease accountdelete.Lease) (accountdelete.DerivedResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhasePurgingPrimary {
		return accountdelete.DerivedPending, accountdelete.ErrInvalidArgument
	}

	var result accountdelete.DerivedResult
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		var err error
		result, err = p.VerifyInternalDerived(ctx, lease, p.VerifyEmptyAccountAnalysis, p.verifyCompletedBook)
		return err
	})
	if err != nil {
		return accountdelete.DerivedPending, err
	}
	return result, nil
}
