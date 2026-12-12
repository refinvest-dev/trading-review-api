package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type AccountBookVerificationParticipants struct {
	Dependency     accountdelete.BookDependencyVerification
	VerifyRecord   bookdelete.VerifyCompletedBook
	VerifyAnalysis bookdelete.VerifyCompletedBook
}

type RunAccountBookVerification func(context.Context, func(context.Context, AccountBookVerificationParticipants) error) error

func (w *AccountWorker) VerifyBookDependency(ctx context.Context, lease accountdelete.Lease, bookID int64) (accountdelete.BookDependencyProof, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs || bookID <= 0 {
		return accountdelete.BookDependencyProof{}, accountdelete.ErrInvalidArgument
	}

	var proof accountdelete.BookDependencyProof
	err := w.withDependencyTx(ctx, func(ctx context.Context, p AccountBookVerificationParticipants) error {
		ref, err := p.Dependency.Resolve(ctx, lease, bookID)
		if err != nil {
			return err
		}
		if err := p.VerifyRecord(ctx, ref); err != nil {
			return err
		}
		if err := p.VerifyAnalysis(ctx, ref); err != nil {
			return err
		}

		proof, err = p.Dependency.Record(ctx, lease, ref)
		return err
	})
	if err != nil {
		if errors.Is(err, bookdelete.ErrIntegrity) {
			return accountdelete.BookDependencyProof{}, accountdelete.ErrBookProofUnconfirmed
		}
		if errors.Is(err, bookdelete.ErrUnavailable) {
			return accountdelete.BookDependencyProof{}, accountdelete.ErrUnavailable
		}
		return accountdelete.BookDependencyProof{}, err
	}
	return proof, nil
}
