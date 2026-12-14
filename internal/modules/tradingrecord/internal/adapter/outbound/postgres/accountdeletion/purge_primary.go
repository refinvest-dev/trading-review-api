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

func (s Store) purgePrimary(
	ctx context.Context, offered accountdelete.Lease, verifyEmptyAnalysis accountdelete.VerifyEmptyAnalysis,
	verifyBook bookdelete.VerifyCompletedBook,
) (bookdelete.PrimaryPurgeResult, error) {
	const unconfirmed = bookdelete.PrimaryPurgeUnconfirmed
	if offered.Phase != accountdelete.PhasePurgingPrimary || verifyEmptyAnalysis == nil || verifyBook == nil {
		return unconfirmed, accountdelete.ErrInvalidArgument
	}

	lease, present, err := s.lockCurrentPurgeLease(ctx, offered)
	if err != nil {
		return unconfirmed, err
	}
	recorded, err := s.checkPrimaryCheckpoint(ctx, lease, present)
	if err != nil {
		return unconfirmed, err
	}

	ready, err := s.primaryDependenciesReady(ctx, lease)
	if err != nil {
		return unconfirmed, err
	}
	if !ready {
		if recorded {
			return unconfirmed, accountdelete.ErrIntegrity
		}
		return unconfirmed, nil
	}
	if err := verifyEmptyAnalysis(ctx, lease); err != nil {
		return unconfirmed, err
	}
	if err := s.verifyPrimaryBookDependencies(ctx, lease, verifyBook); err != nil {
		return unconfirmed, err
	}

	if present {
		if lease.Version == math.MaxInt64 {
			return unconfirmed, accountdelete.ErrIntegrity
		}
		removed, err := s.scope.Exec(ctx, s.pool, deleteAccountPrimary, lease.AccountID, lease.OwnerID, lease.Generation)
		if err != nil {
			return unconfirmed, unavailable(err)
		}
		if removed != 1 {
			return unconfirmed, accountdelete.ErrIntegrity
		}
	}
	if err := s.verifyAccountPrimaryAbsent(ctx, lease); err != nil {
		return unconfirmed, err
	}
	if recorded {
		if _, err := s.checkPrimaryCheckpoint(ctx, lease, false); err != nil {
			return unconfirmed, err
		}
		return bookdelete.PrimaryPurgeAlreadyRecorded, nil
	}
	if err := s.recordPrimaryPurge(ctx, lease); err != nil {
		return unconfirmed, err
	}
	return bookdelete.PrimaryPurgeRecorded, nil
}

func (s Store) lockCurrentPurgeLease(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, bool, error) {
	current, present, err := s.lockAccountPurge(ctx, offered)
	if err != nil {
		return accountdelete.Lease{}, false, err
	}
	if current.Version != offered.Version || current.Phase != offered.Phase {
		return accountdelete.Lease{}, false, accountdelete.ErrLeaseLost
	}
	return current, present, nil
}

func (s Store) lockAccountPurge(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, bool, error) {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return accountdelete.Lease{}, false, unavailable(err)
	}
	if err := s.lockAccountControl(ctx, offered); err != nil {
		return accountdelete.Lease{}, false, err
	}

	var present bool
	err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$1)`,
		[]any{offered.AccountID}, &present)
	if err != nil {
		return accountdelete.Lease{}, false, unavailable(err)
	}
	if present {
		if err := s.lockLiveAccount(ctx, offered); err != nil {
			return accountdelete.Lease{}, false, err
		}
	}

	current, err := s.lockAccountRequest(ctx, offered)
	if err != nil {
		return accountdelete.Lease{}, false, err
	}
	return current, present, nil
}

func (s Store) checkPrimaryCheckpoint(ctx context.Context, lease accountdelete.Lease, present bool) (bool, error) {
	var recorded, valid, beforeDeadline bool
	err := s.scope.Scan(ctx, s.pool, accountPrimaryCheckpoint, accountLeaseIdentity(lease),
		&recorded, &valid, &beforeDeadline)
	if err != nil {
		return false, leaseError(err)
	}
	// The root's absence and PRIMARY_DATA must have committed together.
	if !valid || present == recorded {
		return false, accountdelete.ErrIntegrity
	}
	if present && !beforeDeadline {
		return false, accountdelete.ErrExecutionDeadline
	}
	return recorded, nil
}

func (s Store) recordPrimaryPurge(ctx context.Context, lease accountdelete.Lease) error {
	at, err := s.yieldPrimaryLease(ctx, lease, 0)
	if err != nil {
		return err
	}
	inserted, err := s.scope.Exec(ctx, s.pool, recordAccountPrimary, lease.RequestID, at)
	if err != nil {
		return unavailable(err)
	}
	if inserted != 1 {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func (s Store) yieldPrimaryLease(ctx context.Context, lease accountdelete.Lease, delay time.Duration) (time.Time, error) {
	var at time.Time
	args := append(accountLeaseIdentity(lease), delay.Milliseconds())
	err := s.scope.Scan(ctx, s.pool, yieldAccountPrimaryLease, args, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, windowErr := s.executionWindow(ctx, lease); windowErr != nil {
			return time.Time{}, windowErr
		}
		return time.Time{}, accountdelete.ErrIntegrity
	}
	if err != nil {
		return time.Time{}, unavailable(err)
	}
	return at, nil
}
