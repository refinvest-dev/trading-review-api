package accountdeletion

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"
)

type internalPrimaryState struct {
	count    int64
	recorded bool
}

func (s Store) purgeInternalBookPrimary(
	ctx context.Context, offered accountdelete.Lease, verifyEmptyAnalysis accountdelete.VerifyEmptyAnalysis,
) (bookdelete.PrimaryPurgeResult, error) {
	const unconfirmed = bookdelete.PrimaryPurgeUnconfirmed
	if offered.Phase != accountdelete.PhasePurgingPrimary || verifyEmptyAnalysis == nil {
		return unconfirmed, accountdelete.ErrInvalidArgument
	}

	lease, err := s.lockInternalBookPrimaryLease(ctx, offered)
	if err != nil {
		return unconfirmed, err
	}
	if _, err := s.checkPrimaryCheckpoint(ctx, lease, true); err != nil {
		return unconfirmed, err
	}
	state, err := s.internalBookPrimaryState(ctx, lease)
	if err != nil || state.count == 0 {
		return unconfirmed, err
	}
	if state.recorded {
		if err := verifyEmptyAnalysis(ctx, lease); err != nil {
			return unconfirmed, err
		}
	}
	if err := s.requireInternalReprocessingAbsent(ctx, lease); err != nil {
		return unconfirmed, err
	}

	if state.recorded {
		if err := s.verifyRetainedInternalPrimary(ctx, lease); err != nil {
			return unconfirmed, err
		}
		if _, err := s.executionWindow(ctx, lease); err != nil {
			return unconfirmed, err
		}
		return bookdelete.PrimaryPurgeAlreadyRecorded, nil
	}
	if lease.Version == math.MaxInt64 {
		return unconfirmed, accountdelete.ErrIntegrity
	}
	if err := s.requirePrimaryCancellationEvidence(ctx, lease); err != nil {
		return unconfirmed, err
	}
	// Runs reference their Revision, so they go first.
	if s.runs.Purge == nil {
		return unconfirmed, accountdelete.ErrIntegrity
	}
	if err := s.runs.Purge(ctx, lease); err != nil {
		return unconfirmed, err
	}
	if err := verifyEmptyAnalysis(ctx, lease); err != nil {
		return unconfirmed, err
	}
	if err := s.removeInternalPrimaryRows(ctx, lease, state.count); err != nil {
		return unconfirmed, err
	}
	if err := s.lockLiveAccount(ctx, lease); err != nil {
		return unconfirmed, err
	}
	at, err := s.yieldPrimaryLease(ctx, lease, 0)
	if err != nil {
		return unconfirmed, err
	}
	inserted, err := s.scope.Exec(ctx, s.pool, recordInternalBookPrimary, lease.RequestID, at)
	if err != nil {
		return unconfirmed, unavailable(err)
	}
	if inserted != state.count {
		return unconfirmed, accountdelete.ErrIntegrity
	}
	if err := s.verifyRetainedInternalPrimaryControl(ctx, lease); err != nil {
		return unconfirmed, err
	}
	return bookdelete.PrimaryPurgeRecorded, nil
}

func (s Store) lockInternalBookPrimaryLease(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, error) {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return accountdelete.Lease{}, unavailable(err)
	}
	if err := s.lockAccountRoot(ctx, offered); err != nil {
		return accountdelete.Lease{}, err
	}

	_, err := s.scope.Exec(ctx, s.pool, lockInternalPrimaryBooks, offered.RequestID, offered.OwnerID, offered.AccountID)
	if err != nil {
		return accountdelete.Lease{}, unavailable(err)
	}
	current, err := s.lockAccountRequest(ctx, offered)
	if err != nil {
		return accountdelete.Lease{}, err
	}
	if current.Phase != offered.Phase || current.Version != offered.Version {
		return accountdelete.Lease{}, accountdelete.ErrLeaseLost
	}
	return current, nil
}

func (s Store) internalBookPrimaryState(ctx context.Context, lease accountdelete.Lease) (internalPrimaryState, error) {
	var count, recorded int64
	var valid bool
	err := s.scope.Scan(ctx, s.pool, internalPrimaryInventory, []any{lease.RequestID}, &count, &recorded, &valid)
	if err != nil {
		return internalPrimaryState{}, unavailable(err)
	}
	if !valid || (recorded != 0 && recorded != count) {
		return internalPrimaryState{}, accountdelete.ErrIntegrity
	}
	return internalPrimaryState{count: count, recorded: recorded != 0}, nil
}

func (s Store) lockRetainedInternalBooks(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, bool, error) {
	if offered.Phase != accountdelete.PhasePurgingPrimary {
		return accountdelete.Lease{}, false, accountdelete.ErrInvalidArgument
	}
	lease, present, err := s.lockCurrentPurgeLease(ctx, offered)
	if err != nil {
		return accountdelete.Lease{}, false, err
	}
	if !present {
		return accountdelete.Lease{}, false, accountdelete.ErrExecutionControl
	}
	if _, err := s.checkPrimaryCheckpoint(ctx, lease, present); err != nil {
		return accountdelete.Lease{}, false, err
	}
	state, err := s.internalBookPrimaryState(ctx, lease)
	if err != nil || !state.recorded {
		return lease, false, err
	}
	if err := s.verifyRetainedInternalPrimary(ctx, lease); err != nil {
		return accountdelete.Lease{}, false, err
	}
	return lease, true, nil
}

func (s Store) removeInternalPrimaryRows(ctx context.Context, lease accountdelete.Lease, count int64) error {
	var revisionsBound bool
	err := s.scope.Scan(ctx, s.pool, bindInternalRevisionBooks, []any{lease.RequestID}, &revisionsBound)
	if err != nil {
		return unavailable(err)
	}
	if !revisionsBound {
		return accountdelete.ErrIntegrity
	}

	inserted, err := s.scope.Exec(ctx, s.pool, insertInternalBookTombstones, lease.RequestID)
	if err != nil {
		return unavailable(err)
	}
	if inserted != count {
		return accountdelete.ErrIntegrity
	}
	rows, err := deletionworkset.InternalBookPrimary(ctx, s.pool, s.scope)
	if err != nil {
		return unavailable(err)
	}
	if err := rows.Delete(ctx, lease.RequestID); err != nil {
		return unavailable(err)
	}
	return verifyInternalPrimaryMaterial(ctx, rows, lease.RequestID)
}

func (s Store) verifyRetainedInternalPrimary(ctx context.Context, lease accountdelete.Lease) error {
	if err := s.verifyRetainedInternalPrimaryControl(ctx, lease); err != nil {
		return err
	}
	rows, err := deletionworkset.InternalBookPrimary(ctx, s.pool, s.scope)
	if err != nil {
		return unavailable(err)
	}
	return verifyInternalPrimaryMaterial(ctx, rows, lease.RequestID)
}

func (s Store) verifyRetainedInternalPrimaryControl(ctx context.Context, lease accountdelete.Lease) error {
	var valid bool
	err := s.scope.Scan(ctx, s.pool, retainedInternalBookControl,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID}, &valid)
	if err != nil {
		return unavailable(err)
	}
	if !valid {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func (s Store) requireInternalReprocessingAbsent(ctx context.Context, lease accountdelete.Lease) error {
	var absent bool
	err := s.scope.Scan(ctx, s.pool, internalReprocessingAbsent, []any{lease.RequestID}, &absent)
	if err != nil {
		return unavailable(err)
	}
	if !absent {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func verifyInternalPrimaryMaterial(ctx context.Context, rows deletionworkset.BookPrimaryRows, requestID int64) error {
	absent, err := rows.Absent(ctx, requestID)
	if err != nil {
		return unavailable(err)
	}
	if !absent {
		return accountdelete.ErrIntegrity
	}
	return nil
}
