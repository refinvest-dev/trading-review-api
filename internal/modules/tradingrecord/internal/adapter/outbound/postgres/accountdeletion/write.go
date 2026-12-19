package accountdeletion

import (
	"context"
	"math"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"
)

func (s Store) storeNew(ctx context.Context, cmd accountdelete.Command, target accountdelete.Target, requestID int64, counts accountdelete.RelatedCounts) (accountdelete.Receipt, error) {
	if requestID <= 0 || target.ID != cmd.AccountID || target.Generation < 0 || target.Generation == math.MaxInt64 ||
		target.Version < 0 || target.Version == math.MaxInt64 || counts.AnalysisRuns < 0 || counts.ReprocessingRuns < 0 {
		return accountdelete.Receipt{}, accountdelete.ErrIntegrity
	}

	var requestedAt time.Time
	var expectedBooks int64
	err := s.scope.Scan(ctx, s.pool, insertRequest,
		[]any{requestID, cmd.OwnerID, target.ID, target.Generation + 1, counts.AnalysisRuns, counts.ReprocessingRuns},
		&requestedAt, &expectedBooks)
	if err != nil {
		return accountdelete.Receipt{}, unavailable(err)
	}

	if err := s.blockAccount(ctx, cmd, target, requestID, requestedAt); err != nil {
		return accountdelete.Receipt{}, err
	}
	if err := s.captureAccountWorkset(ctx, cmd, requestID, expectedBooks, requestedAt); err != nil {
		return accountdelete.Receipt{}, err
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_idempotency (owner_member_id,operation_id,request_key,payload_fingerprint,resource_id)
VALUES ($1,$2,$3,$4,$5)`, cmd.OwnerID, operation, cmd.Key, fingerprint(target.ID), requestID)
	if err != nil {
		return accountdelete.Receipt{}, unavailable(err)
	}

	saved, err := s.loadReceipt(ctx, cmd, requestID)
	if err != nil {
		return accountdelete.Receipt{}, err
	}
	if saved.State != "REQUESTED" || saved.Generation != target.Generation+1 ||
		saved.Affected.SnapshotStatus != "REQUEST_TIME_SNAPSHOT" ||
		saved.Affected.AnalysisRuns != counts.AnalysisRuns || saved.Affected.ReprocessingRuns != counts.ReprocessingRuns {
		return accountdelete.Receipt{}, accountdelete.ErrIntegrity
	}

	return saved, nil
}

func (s Store) blockAccount(ctx context.Context, cmd accountdelete.Command, target accountdelete.Target, requestID int64, at time.Time) error {
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=deletion_generation+1,
    version=version+1,updated_at=GREATEST(updated_at,$5)
WHERE id=$1 AND owner_member_id=$2 AND deletion_generation=$3 AND version=$4 AND status IN ('ACTIVE','ARCHIVED')`,
		target.ID, cmd.OwnerID, target.Generation, target.Version, at)
	if err != nil {
		return unavailable(err)
	}
	if updated != 1 {
		return accountdelete.ErrIntegrity
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deleted_resources (owner_member_id,target_type,target_id,deletion_request_id)
VALUES ($1,'TRADING_ACCOUNT',$2,$3)`, cmd.OwnerID, target.ID, requestID)
	if err != nil {
		return unavailable(err)
	}

	return nil
}

func (s Store) captureAccountWorkset(ctx context.Context, cmd accountdelete.Command, requestID, expectedBooks int64, requestedAt time.Time) error {
	args := []any{requestID, cmd.OwnerID, cmd.AccountID}
	var capturedBooks int64
	if err := s.scope.Scan(ctx, s.pool, captureBooks, args, &capturedBooks); err != nil {
		return unavailable(err)
	}
	if capturedBooks != expectedBooks {
		return accountdelete.ErrIntegrity
	}
	if _, err := s.scope.Exec(ctx, s.pool, captureUnresolvedBooks, args...); err != nil {
		return unavailable(err)
	}
	// A Session with its own unfinished request keeps that work.
	if err := deletionworkset.DelegateInternalBookSessions(ctx, s.pool, s.scope, requestID); err != nil {
		return unavailable(err)
	}
	if _, err := s.scope.Exec(ctx, s.pool, captureInternalBookRows, requestID, cmd.OwnerID, cmd.AccountID); err != nil {
		return unavailable(err)
	}
	if err := deletionworkset.Save(ctx, s.pool, s.scope, requestID, requestedAt); err != nil {
		return unavailable(err)
	}

	return nil
}

const insertRequest = `
WITH books AS (
    SELECT id FROM trading_books WHERE account_id=$3 AND owner_member_id=$2
), sessions AS (
    SELECT s.id,s.trading_book_id FROM trading_import_sessions s JOIN books b ON b.id=s.trading_book_id
    WHERE s.owner_member_id=$2
), request_time AS (
    SELECT statement_timestamp() AS at
)
INSERT INTO trading_deletion_requests (
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,count_snapshot_status,
    requested_at,revoked_at,updated_at,backup_purge_due_at)
SELECT $1,$2,'TRADING_ACCOUNT',$3,'ACCOUNT_SUBTREE','REQUESTED',$4,
    1,(SELECT count(*) FROM books),(SELECT count(*) FROM sessions),
    (SELECT count(*) FROM trading_source_artifacts a JOIN sessions s ON s.id=a.import_session_id),
    (SELECT count(*) FROM trading_ledger_revisions v JOIN sessions s
        ON s.id=v.import_session_id AND s.trading_book_id=v.trading_book_id),
    $5,$6,'REQUEST_TIME_SNAPSHOT',at,at,at,at+interval '720 hours'
FROM request_time
RETURNING requested_at,book_count`
