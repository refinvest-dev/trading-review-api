package accountdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const copyRetryDelay = 5 * time.Second

func (s Store) planTemporaryCopy(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook,
) (accountdelete.TemporaryCopyPlan, error) {
	target, err := s.loadTemporaryCopy(ctx, lease, book)
	if err != nil || target.Kind == "" {
		return accountdelete.TemporaryCopyPlan{}, err
	}
	until, err := s.executionWindow(ctx, lease)
	if err != nil {
		return accountdelete.TemporaryCopyPlan{}, err
	}
	return accountdelete.TemporaryCopyPlan{Target: target, ExecuteBefore: until}, nil
}

func (s Store) finishTemporaryCopy(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook,
	target accountdelete.TemporaryCopyTarget, result bookdelete.CopyResult,
) error {
	if target.Kind == "" || (result != bookdelete.CopyAbsent && result != bookdelete.CopyPending) {
		return accountdelete.ErrIntegrity
	}
	current, err := s.loadTemporaryCopy(ctx, lease, book)
	if err != nil {
		return err
	}
	if current != target {
		return accountdelete.ErrIntegrity
	}

	var delay time.Duration
	if result == bookdelete.CopyPending {
		delay = copyRetryDelay
	}
	checkedAt, err := s.yieldCancellation(ctx, lease, delay)
	if err != nil || result == bookdelete.CopyPending {
		return err
	}

	var changed int64
	switch target.Kind {
	case accountdelete.LegacySpool:
		changed, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_worksets SET legacy_copies_verified_at=$2
WHERE request_id=$1 AND legacy_copies_verified_at IS NULL`, lease.RequestID, checkedAt)
	case accountdelete.RevisionCopy:
		changed, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_revision_tasks SET verified_at=$3
WHERE request_id=$1 AND revision_id=$2::text::uuid AND verified_at IS NULL`, lease.RequestID, target.ID, checkedAt)
	default:
		changed, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_copy_tasks SET verified_at=$5
WHERE request_id=$1 AND scope_type=$2 AND scope_id=$3 AND artifact_role=$4 AND verified_at IS NULL`,
			lease.RequestID, target.Kind, target.ID, target.Role, checkedAt)
	}
	if err != nil {
		return unavailable(err)
	}
	if changed != 1 {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func (s Store) loadTemporaryCopy(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook,
) (accountdelete.TemporaryCopyTarget, error) {
	var target accountdelete.TemporaryCopyTarget
	if err := s.lockTemporaryCopies(ctx, lease, book); err != nil {
		return target, err
	}

	var valid bool
	args := temporaryInventoryArgs(lease)
	if book.ID == 0 {
		var pending bool
		err := s.scope.Scan(ctx, s.pool, temporaryInventory+`
SELECT valid,legacy_copies_verified_at IS NULL FROM inventory_check`, args, &valid, &pending)
		if err := temporaryInventoryError(valid, err); err != nil {
			return target, err
		}
		if pending {
			target.Kind = accountdelete.LegacySpool
		}
		return target, nil
	}

	artifact := &target.Artifact
	err := s.scope.Scan(ctx, s.pool, nextInternalCopy, append(args, book.ID),
		&valid, &target.Kind, &target.ID, &target.Role, &target.Session,
		&artifact.ArtifactID, &artifact.Role, &artifact.ObjectKey)
	if err := temporaryInventoryError(valid, err); err != nil {
		return accountdelete.TemporaryCopyTarget{}, err
	}
	if target.Kind == accountdelete.RawSlotCopy || target.Kind == accountdelete.ArtifactCopy {
		artifact.Kind = bookdelete.ArtifactCopyKind(target.Kind)
		artifact.SessionID = target.Session
	}
	return target, nil
}

func (s Store) verifyTemporaryCopies(ctx context.Context, lease accountdelete.Lease) (bookdelete.TemporaryCopiesResult, error) {
	if err := s.lockTemporaryCopies(ctx, lease, accountdelete.InternalBook{}); err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}

	var valid, ready, recorded, checkpointValid bool
	err := s.scope.Scan(ctx, s.pool, accountTemporaryCopies, temporaryInventoryArgs(lease),
		&valid, &ready, &recorded, &checkpointValid)
	if err := temporaryInventoryError(valid && checkpointValid, err); err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}
	if recorded {
		if !ready {
			return bookdelete.TemporaryCopiesPending, accountdelete.ErrIntegrity
		}
		return bookdelete.TemporaryCopiesAlreadyRecorded, nil
	}
	if !ready {
		return bookdelete.TemporaryCopiesPending, nil
	}

	checkedAt, err := s.yieldCancellation(ctx, lease, 0)
	if err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}
	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,'TEMPORARY_COPIES',$2)`,
		lease.RequestID, checkedAt)
	if err != nil {
		return bookdelete.TemporaryCopiesPending, unavailable(err)
	}
	return bookdelete.TemporaryCopiesRecorded, nil
}

func (s Store) lockTemporaryCopies(ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook) error {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return unavailable(err)
	}
	if book.ID != 0 {
		return s.lockInternalBookExecution(ctx, lease, book)
	}
	if err := s.lockAccountRoot(ctx, lease); err != nil {
		return err
	}
	return s.lockCancellationRequest(ctx, lease)
}

func temporaryInventoryArgs(lease accountdelete.Lease) []any {
	return []any{lease.RequestID, lease.OwnerID, lease.AccountID, lease.Generation}
}

func temporaryInventoryError(valid bool, err error) error {
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !valid) {
		return accountdelete.ErrIntegrity
	}
	if err != nil {
		return unavailable(err)
	}
	return nil
}
