package accountdeletion

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s Store) verifyInternalDerived(
	ctx context.Context, offered accountdelete.Lease, verifyEmptyAnalysis accountdelete.VerifyEmptyAnalysis,
	verifyBook bookdelete.VerifyCompletedBook,
) (accountdelete.DerivedResult, error) {
	const pending = accountdelete.DerivedPending
	if verifyEmptyAnalysis == nil || verifyBook == nil {
		return pending, accountdelete.ErrInvalidArgument
	}

	lease, ready, err := s.lockRetainedInternalBooks(ctx, offered)
	if err != nil || !ready {
		return pending, err
	}
	proof, err := s.readInternalDerivedEvidence(ctx, lease)
	if err != nil || !proof.ready {
		return pending, err
	}
	if err := verifyEmptyAnalysis(ctx, lease); err != nil {
		return pending, err
	}
	if err := s.verifyPrimaryBookDependencies(ctx, lease, verifyBook); err != nil {
		return pending, err
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return pending, err
	}
	if proof.recorded {
		return accountdelete.DerivedAlreadyRecorded, nil
	}
	if lease.Version == math.MaxInt64 {
		return pending, accountdelete.ErrIntegrity
	}

	at, err := s.yieldPrimaryLease(ctx, lease, 0)
	if err != nil {
		return pending, err
	}
	recorded, err := s.scope.Exec(ctx, s.pool, recordInternalDerived, lease.RequestID, at)
	if err != nil {
		return pending, unavailable(err)
	}
	if recorded != 1 {
		return pending, accountdelete.ErrIntegrity
	}
	return accountdelete.DerivedRecorded, nil
}

type internalDerivedProof struct {
	ready    bool
	recorded bool
}

func (s Store) readInternalDerivedEvidence(ctx context.Context, lease accountdelete.Lease) (internalDerivedProof, error) {
	var proof internalDerivedProof
	var valid bool
	err := s.scope.Scan(ctx, s.pool, internalDerivedEvidence, []any{lease.RequestID, lease.OwnerID, lease.Generation},
		&valid, &proof.ready, &proof.recorded)
	if err != nil {
		return internalDerivedProof{}, unavailable(err)
	}
	if !valid || (proof.recorded && !proof.ready) {
		return internalDerivedProof{}, accountdelete.ErrIntegrity
	}
	if err := s.requireInternalReprocessingAbsent(ctx, lease); err != nil {
		return internalDerivedProof{}, err
	}
	return proof, nil
}
