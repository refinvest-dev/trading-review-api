package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type AccountDeletionParticipants struct {
	Dependency                 accountdelete.BookDependencyVerification
	VerifyRecord               bookdelete.VerifyCompletedBook
	VerifyAnalysis             bookdelete.VerifyCompletedBook
	VerifyEmptyAccountAnalysis accountdelete.VerifyEmptyAnalysis
	PurgePrimary               accountdelete.PrimaryPurge
	PurgeInternalBookPrimary   accountdelete.PurgeInternalBookPrimary
	VerifyInternalRawStorage   accountdelete.VerifyInternalRawStorage
	VerifyInternalDerived      accountdelete.VerifyInternalDerived
	BeginObjectPurge           accountdelete.BeginObjectPurge
	Complete                   accountdelete.Complete
}

type RunAccountDeletionParticipants func(context.Context, func(context.Context, AccountDeletionParticipants) error) error

func (w *AccountWorker) VerifyBookDependency(ctx context.Context, lease accountdelete.Lease, bookID int64) (accountdelete.BookDependencyProof, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs || bookID <= 0 {
		return accountdelete.BookDependencyProof{}, accountdelete.ErrInvalidArgument
	}

	var proof accountdelete.BookDependencyProof
	err := w.withParticipantsTx(ctx, func(ctx context.Context, p AccountDeletionParticipants) error {
		ref, err := p.Dependency.Resolve(ctx, lease, bookID)
		if err != nil {
			return err
		}
		if err := p.verifyCompletedBook(ctx, ref); err != nil {
			return err
		}

		proof, err = p.Dependency.Record(ctx, lease, ref)
		return err
	})
	if err != nil {
		return accountdelete.BookDependencyProof{}, err
	}
	return proof, nil
}

func (p AccountDeletionParticipants) verifyCompletedBook(ctx context.Context, ref bookdelete.CompletedBook) error {
	err := p.VerifyRecord(ctx, ref)
	if err == nil {
		err = p.VerifyAnalysis(ctx, ref)
	}
	switch {
	case errors.Is(err, bookdelete.ErrIntegrity):
		return accountdelete.ErrBookProofUnconfirmed
	case errors.Is(err, bookdelete.ErrUnavailable):
		return accountdelete.ErrUnavailable
	default:
		return err
	}
}
