package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) PlanLegacyCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.LegacyCopyPlan, error) {
	target, err := s.loadLegacyCopy(ctx, lease)
	if err != nil || target.Kind == 0 {
		return bookdelete.LegacyCopyPlan{}, err
	}
	before, err := s.cancellationExecutionWindow(ctx, lease)
	if err != nil {
		return bookdelete.LegacyCopyPlan{}, err
	}
	return bookdelete.LegacyCopyPlan{Target: target, ExecuteBefore: before}, nil
}

func (s *Store) FinishLegacyCopy(ctx context.Context, lease bookdelete.Lease, target bookdelete.LegacyCopyTarget, result bookdelete.CopyResult) error {
	if target.Kind == 0 || lease.Version == math.MaxInt64 ||
		(result != bookdelete.CopyAbsent && result != bookdelete.CopyPending) {
		return bookdelete.ErrIntegrity
	}
	current, err := s.loadLegacyCopy(ctx, lease)
	if err != nil {
		return err
	}
	if current != target {
		return bookdelete.ErrIntegrity
	}

	var delay time.Duration
	if result == bookdelete.CopyPending {
		delay = copyRetryDelay
	}
	checkedAt, err := s.finishCancellationLease(ctx, lease, delay)
	if err != nil || result == bookdelete.CopyPending {
		return err
	}

	var changed int64
	switch target.Kind {
	case bookdelete.LegacyRevisionFiles:
		changed, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_revision_tasks SET verified_at=$3
WHERE request_id=$1 AND revision_id=$2::text::uuid AND verified_at IS NULL`, lease.RequestID, target.RevisionID, checkedAt)
	case bookdelete.LegacyResultSpool:
		changed, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_worksets SET legacy_copies_verified_at=$2
WHERE request_id=$1 AND legacy_copies_verified_at IS NULL`, lease.RequestID, checkedAt)
	default:
		return bookdelete.ErrIntegrity
	}
	if err != nil {
		return unavailable(err)
	}
	if changed != 1 {
		return bookdelete.ErrIntegrity
	}
	return nil
}

func (s *Store) loadLegacyCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.LegacyCopyTarget, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.LegacyCopyTarget{}, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return bookdelete.LegacyCopyTarget{}, unavailable(err)
	}
	parentID, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return bookdelete.LegacyCopyTarget{}, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return bookdelete.LegacyCopyTarget{}, err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return bookdelete.LegacyCopyTarget{}, err
	}

	var revisionID string
	var valid bool
	err = s.scope.Scan(ctx, s.pool, nextRevisionCopy, []any{lease.RequestID, int64(parentID), lease.BookID, lease.OwnerID}, &revisionID, &valid)
	switch {
	case err == nil && valid:
		return bookdelete.LegacyCopyTarget{Kind: bookdelete.LegacyRevisionFiles, RevisionID: revisionID}, nil
	case err == nil:
		return bookdelete.LegacyCopyTarget{}, bookdelete.ErrIntegrity
	case !errors.Is(err, pgx.ErrNoRows):
		return bookdelete.LegacyCopyTarget{}, unavailable(err)
	}

	var spoolPending bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT legacy_copies_verified_at IS NULL FROM trading_deletion_worksets WHERE request_id=$1`,
		[]any{lease.RequestID}, &spoolPending)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.LegacyCopyTarget{}, bookdelete.ErrIntegrity
	}
	if err != nil {
		return bookdelete.LegacyCopyTarget{}, unavailable(err)
	}
	if spoolPending {
		return bookdelete.LegacyCopyTarget{Kind: bookdelete.LegacyResultSpool}, nil
	}
	return bookdelete.LegacyCopyTarget{}, nil
}

const nextRevisionCopy = `
WITH pending AS (
    SELECT revision_id FROM trading_deletion_revision_tasks
    WHERE request_id=$1 AND verified_at IS NULL ORDER BY revision_id LIMIT 1
)
SELECT p.revision_id::text,
       (p.revision_id<>'00000000-0000-0000-0000-000000000000' AND r.trading_book_id=$3
        AND w.account_id=$2 AND w.book_id=$3 AND s.trading_book_id=$3 AND s.owner_member_id=$4) IS TRUE
FROM pending p
LEFT JOIN trading_ledger_revisions r ON r.id=p.revision_id
LEFT JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=r.import_session_id
LEFT JOIN trading_import_sessions s ON s.id=r.import_session_id`
