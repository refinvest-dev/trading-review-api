package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) LoadByID(ctx context.Context, owner account.OwnerID, id int64) (persistence.BookDeletionReceipt, error) {
	var r persistence.BookDeletionReceipt
	// A single statement keeps progress and the request's immutable receipt in one snapshot.
	err := s.scope.Scan(ctx, s.pool, `
SELECT r.id, r.owner_member_id, r.target_type, r.target_id, r.requested_scope, r.deletion_generation, r.state,
       r.account_count, r.book_count, r.import_session_count, r.artifact_count,
       r.ledger_revision_count, r.analysis_run_count, r.reprocessing_run_count, r.count_snapshot_status,
       r.revoked_at, r.requested_at, r.updated_at, r.backup_purge_due_at, r.completed_at, r.failure_code,
       ARRAY(SELECT c.component FROM trading_deletion_checkpoints c WHERE c.request_id=r.id ORDER BY c.component),
       NOT EXISTS (
           SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id
           AND (c.verified_at < r.requested_at OR c.verified_at > r.updated_at)
       )
FROM trading_deletion_requests r
WHERE r.id=$1 AND r.owner_member_id=$2`, []any{id, int64(owner)},
		&r.ID, &r.Owner, &r.TargetType, &r.BookID, &r.RequestedScope, &r.Generation, &r.State,
		&r.Affected.Accounts, &r.Affected.Books, &r.Affected.ImportSessions, &r.Affected.Artifacts,
		&r.Affected.LedgerRevisions, &r.Affected.AnalysisRuns, &r.Affected.ReprocessingRuns, &r.Affected.SnapshotStatus,
		&r.RevokedAt, &r.RequestedAt, &r.UpdatedAt, &r.BackupPurgeDueAt, &r.CompletedAt, &r.FailureCode,
		&r.VerifiedComponents, &r.CheckpointsValid,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.BookDeletionReceipt{}, bookdelete.ErrNotFound
	}
	if err != nil {
		return persistence.BookDeletionReceipt{}, unavailable(err)
	}
	return r, nil
}
