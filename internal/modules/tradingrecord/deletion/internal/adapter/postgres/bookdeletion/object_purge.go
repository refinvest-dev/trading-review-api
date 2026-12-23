package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) BeginObjectPurge(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	if lease.Version == math.MaxInt64 {
		return nil, bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return nil, unavailable(err)
	}

	// After PRIMARY_DATA the Book row is gone. Mutation is confined to its
	// original request and checkpoint, with the retained tombstone as authority.
	if err := s.lockRetainedExecutionRequest(ctx, lease); err != nil {
		return nil, err
	}
	if _, err := s.readObjectPurgeEntry(ctx, lease); err != nil {
		return nil, err
	}

	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.verifyPrimaryMaterialAbsent(ctx, lease.RequestID, rows); err != nil {
		return nil, err
	}
	var covered bool
	err = s.scope.Scan(ctx, s.pool, s.kind.derivedEvidence, []any{lease.RequestID}, &covered)
	if err != nil {
		return nil, unavailable(err)
	}
	if !covered || s.runs.VerifyAbsent == nil {
		return nil, bookdelete.ErrIntegrity
	}
	if err := s.runs.VerifyAbsent(ctx, lease); err != nil {
		return nil, err
	}

	// Re-read the lease after checking the retained rows, including on replay.
	started, err := s.readObjectPurgeEntry(ctx, lease)
	if err != nil {
		return nil, err
	}
	if started.Phase == bookdelete.PhasePurgingObjects {
		return &started, nil
	}

	return s.recordObjectPurgeEntry(ctx, lease)
}

func (s *Store) readObjectPurgeEntry(ctx context.Context, lease bookdelete.Lease) (bookdelete.Lease, error) {
	started := lease
	var beforeDeadline, valid bool
	err := s.scope.Scan(ctx, s.pool, s.kind.readObjectEntry, bookLeaseArguments(lease),
		&started.Version, &started.Phase, &started.ExpiresAt, &beforeDeadline, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.Lease{}, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return bookdelete.Lease{}, unavailable(err)
	}
	if !valid {
		return bookdelete.Lease{}, bookdelete.ErrIntegrity
	}
	if !beforeDeadline {
		if started.Phase == bookdelete.PhasePurgingObjects {
			return bookdelete.Lease{}, bookdelete.ErrLeaseLost
		}
		return bookdelete.Lease{}, bookdelete.ErrExecutionDeadline
	}

	return started, nil
}

func (s *Store) recordObjectPurgeEntry(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	started := lease
	var checkedAt time.Time
	err := s.scope.Scan(ctx, s.pool, s.kind.beginObjectPurge, bookLeaseArguments(lease),
		&started.Version, &started.Phase, &started.ExpiresAt, &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.readObjectPurgeEntry(ctx, lease); err != nil {
			return nil, err
		}
		return nil, bookdelete.ErrIntegrity
	}
	if err != nil {
		return nil, unavailable(err)
	}

	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,'DERIVED_RESULTS',$2)`, lease.RequestID, checkedAt)
	if err != nil {
		return nil, unavailable(err)
	}
	if inserted != 1 {
		return nil, bookdelete.ErrIntegrity
	}

	return &started, nil
}
