package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

func (s *Store) PurgePrimary(ctx context.Context, lease bookdelete.Lease) (bookdelete.PrimaryPurgeResult, error) {
	const unconfirmed = bookdelete.PrimaryPurgeUnconfirmed
	if lease.Version == math.MaxInt64 {
		return unconfirmed, bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return unconfirmed, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return unconfirmed, unavailable(err)
	}
	if err := s.lockExecutionControl(ctx, lease); err != nil {
		return unconfirmed, err
	}

	// Inspect presence under the shared control. Fresh removals then lock the
	// Account and Book. Replays can continue with the retained rows alone.
	rootPresent, err := s.rootPresent(ctx, lease)
	if err != nil {
		return unconfirmed, err
	}

	var parentID ident.AccountID
	if rootPresent {
		parentID, err = s.kind.lockLive(ctx, s, lease)
		if err != nil {
			return unconfirmed, err
		}
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return unconfirmed, err
	}

	recorded, err := s.checkPrimaryPurge(ctx, lease)
	if err != nil {
		return unconfirmed, err
	}
	// The root's absence and the checkpoint must have committed together.
	if recorded == rootPresent {
		return unconfirmed, bookdelete.ErrIntegrity
	}

	if rootPresent {
		if err := s.requirePrimaryPurgeEvidence(ctx, lease, parentID); err != nil {
			return unconfirmed, err
		}
	}
	// Runs reference their Revision, so they go first.
	if err := s.purgeAnalysisRuns(ctx, lease, recorded); err != nil {
		return unconfirmed, err
	}
	if err := s.purgePrimaryRows(ctx, lease.RequestID, recorded); err != nil {
		return unconfirmed, err
	}
	// The pointer follows the latest Revision, so it moves after the rows did.
	if s.kind.keepsBook {
		if err := s.moveLatestAnalysisRun(ctx, lease, recorded); err != nil {
			return unconfirmed, err
		}
	}
	if recorded {
		return bookdelete.PrimaryPurgeAlreadyRecorded, nil
	}

	if err := s.recordPrimaryPurge(ctx, lease); err != nil {
		return unconfirmed, err
	}

	return bookdelete.PrimaryPurgeRecorded, nil
}

// purgeAnalysisRuns removes the captured Runs, or on a replay confirms that they
// stayed removed.
func (s *Store) purgeAnalysisRuns(ctx context.Context, lease bookdelete.Lease, recorded bool) error {
	if s.runs.Purge == nil || s.runs.VerifyAbsent == nil {
		return bookdelete.ErrIntegrity
	}
	if recorded {
		return s.runs.VerifyAbsent(ctx, lease)
	}

	return s.runs.Purge(ctx, lease)
}

func (s *Store) checkPrimaryPurge(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	var beforeDeadline, valid, recorded bool
	err := s.scope.Scan(ctx, s.pool, s.kind.checkPrimaryPurge, bookLeaseArguments(lease),
		&beforeDeadline, &valid, &recorded)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return false, unavailable(err)
	}

	if !valid {
		return false, bookdelete.ErrIntegrity
	}
	if !beforeDeadline && !recorded {
		return false, bookdelete.ErrExecutionDeadline
	}

	return recorded, nil
}

// The two existing checks bind all live Session, Artifact, Revision, Run,
// attempt, dispatch, and temporary-copy identities to the frozen workset.
func (s *Store) requirePrimaryPurgeEvidence(ctx context.Context, lease bookdelete.Lease, parentID ident.AccountID) error {
	for _, query := range []string{s.kind.computeRuntime, s.kind.temporaryCopies} {
		var valid, ready bool
		var lastProof time.Time
		var checkpoint *time.Time
		err := s.scope.Scan(ctx, s.pool, query,
			[]any{lease.RequestID, int64(parentID), lease.BookID, lease.OwnerID}, &valid, &ready, &lastProof, &checkpoint)
		if err != nil {
			return unavailable(err)
		}
		if !valid || !ready || checkpoint == nil || checkpoint.Before(lastProof) {
			return bookdelete.ErrIntegrity
		}
	}

	return nil
}

func (s *Store) recordPrimaryPurge(ctx context.Context, lease bookdelete.Lease) error {
	var checkedAt time.Time
	err := s.scope.Scan(ctx, s.pool, s.kind.finishPrimaryPurge, bookLeaseArguments(lease), &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.checkPrimaryPurge(ctx, lease); err != nil {
			return err
		}
		return bookdelete.ErrIntegrity
	}
	if err != nil {
		return unavailable(err)
	}

	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,'PRIMARY_DATA',$2)`, lease.RequestID, checkedAt)
	if err != nil {
		return unavailable(err)
	}
	if inserted != 1 {
		return bookdelete.ErrIntegrity
	}

	return nil
}

// rootPresent reports whether the deleted root row is still there. The primary
// removal and its checkpoint commit together.
func (s *Store) rootPresent(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	var present bool
	err := s.scope.Scan(ctx, s.pool, s.kind.rootPresent, []any{lease.RequestID}, &present)
	if err != nil {
		return false, unavailable(err)
	}

	return present, nil
}
