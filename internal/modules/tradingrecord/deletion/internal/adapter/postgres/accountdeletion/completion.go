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

func (s Store) beginObjectPurge(
	ctx context.Context, offered accountdelete.Lease, verifyAnalysis accountdelete.VerifyEmptyAnalysis,
	verifyBook bookdelete.VerifyCompletedBook,
) (*accountdelete.Lease, error) {
	lease, present, err := s.lockAccountPurge(ctx, offered)
	if err != nil {
		return nil, err
	}
	if !matchObjectPurgeLease(offered, lease) {
		return nil, accountdelete.ErrLeaseLost
	}
	recorded, err := s.checkPrimaryCheckpoint(ctx, lease, present)
	if err != nil {
		return nil, err
	}
	if !recorded {
		if lease.Phase == accountdelete.PhasePurgingObjects {
			return nil, accountdelete.ErrIntegrity
		}
		return nil, nil
	}

	internal, err := s.verifyCompletionEvidence(ctx, lease, verifyAnalysis, verifyBook)
	if err != nil {
		return nil, err
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return nil, err
	}
	if lease.Phase == accountdelete.PhasePurgingObjects {
		return &lease, nil
	}
	if lease.Version == math.MaxInt64 {
		return nil, accountdelete.ErrIntegrity
	}

	started := lease
	var at time.Time
	err = s.scope.Scan(ctx, s.pool, advanceAccountObjectPurge, accountLeaseIdentity(lease),
		&started.Version, &started.Phase, &at)
	if err != nil {
		return nil, s.completionWriteError(ctx, lease, err)
	}
	if !internal {
		// Every Book in this scope has its own verified receipt. Record the
		// Account aggregate confirmation at this decision's own timestamp.
		inserted, err := s.scope.Exec(ctx, s.pool, recordDelegatedAccountCheckpoints, lease.RequestID, at)
		if err != nil {
			return nil, unavailable(err)
		}
		if inserted != 3 {
			return nil, accountdelete.ErrIntegrity
		}
	}
	return &started, nil
}

func matchObjectPurgeLease(offered, current accountdelete.Lease) bool {
	if offered.Version == current.Version && offered.Phase == current.Phase {
		return true
	}
	// Recover a lost entry COMMIT response using the same token.
	return offered.Phase == accountdelete.PhasePurgingPrimary && current.Phase == accountdelete.PhasePurgingObjects &&
		offered.Version < math.MaxInt64 && current.Version == offered.Version+1
}

func (s Store) complete(
	ctx context.Context, offered accountdelete.Lease, verifyAnalysis accountdelete.VerifyEmptyAnalysis,
	verifyBook bookdelete.VerifyCompletedBook,
) (bool, error) {
	lease, present, err := s.lockCurrentPurgeLease(ctx, offered)
	if err != nil {
		return false, err
	}
	recorded, err := s.checkPrimaryCheckpoint(ctx, lease, present)
	if err != nil {
		return false, err
	}
	if !recorded || lease.Version == math.MaxInt64 {
		return false, accountdelete.ErrIntegrity
	}
	if _, err := s.verifyCompletionEvidence(ctx, lease, verifyAnalysis, verifyBook); err != nil {
		return false, err
	}

	updated, err := s.scope.Exec(ctx, s.pool, completeAccountDeletion, accountLeaseIdentity(lease)...)
	if err != nil {
		return false, unavailable(err)
	}
	if updated != 1 {
		return false, s.completionWriteError(ctx, lease, pgx.ErrNoRows)
	}
	return true, nil
}

func (s Store) completionWriteError(ctx context.Context, lease accountdelete.Lease, err error) error {
	if !errors.Is(err, pgx.ErrNoRows) {
		return unavailable(err)
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return err
	}
	return accountdelete.ErrIntegrity
}
