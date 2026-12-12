package bookdeletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type recordCounts struct {
	sessions  int64
	artifacts int64
	revisions int64
}

func (s *Store) StoreNew(ctx context.Context, request persistence.NewBookDeletion) error {
	if err := s.requireReadCommitted(ctx); err != nil {
		return err
	}

	counts, requestedAt, err := s.insertRequest(ctx, request)
	if err != nil {
		return err
	}
	if err := s.blockBook(ctx, request, requestedAt); err != nil {
		return err
	}
	if err := s.storeDeletionParent(ctx, request); err != nil {
		return err
	}
	if err := s.captureWorkset(ctx, request, counts, requestedAt); err != nil {
		return err
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_idempotency (owner_member_id, operation_id, request_key, payload_fingerprint, resource_id)
VALUES ($1, 'deleteTradingBook', $2, $3, $4)`, int64(request.Owner), request.Key, request.Fingerprint, request.ID)
	if err != nil {
		return unavailable(err)
	}

	return nil
}

func (s *Store) storeDeletionParent(ctx context.Context, request persistence.NewBookDeletion) error {
	target := request.Target
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_book_deletion_parents (request_id,owner_member_id,account_id,book_id,deletion_generation)
VALUES ($1,$2,$3,$4,$5)`, request.ID, int64(request.Owner), target.AccountID, target.BookID, target.Generation+1)
	if err != nil {
		return unavailable(err)
	}

	return nil
}

func (s *Store) insertRequest(ctx context.Context, request persistence.NewBookDeletion) (recordCounts, time.Time, error) {
	var counts recordCounts
	var requestedAt time.Time
	err := s.scope.Scan(ctx, s.pool, `
WITH sessions AS (
    SELECT id, trading_book_id FROM trading_import_sessions WHERE owner_member_id=$2 AND trading_book_id=$3
), request_time AS (
    SELECT statement_timestamp() AS at
)
INSERT INTO trading_deletion_requests (
    id, owner_member_id, target_type, target_id, requested_scope, state, deletion_generation,
    account_count, book_count, import_session_count, artifact_count, ledger_revision_count,
    analysis_run_count, reprocessing_run_count, count_snapshot_status,
    requested_at, revoked_at, updated_at, backup_purge_due_at)
SELECT $1, $2, 'TRADING_BOOK', $3, 'BOOK_SUBTREE', 'REQUESTED', $4,
    0, 1,
    (SELECT count(*) FROM sessions),
    (SELECT count(*) FROM trading_source_artifacts a JOIN sessions s ON s.id=a.import_session_id),
    (SELECT count(*) FROM trading_ledger_revisions v JOIN sessions s
        ON s.id=v.import_session_id AND s.trading_book_id=v.trading_book_id),
    $5, $6, 'REQUEST_TIME_SNAPSHOT', at, at, at, at + interval '720 hours'
FROM request_time
RETURNING import_session_count, artifact_count, ledger_revision_count, requested_at`,
		[]any{request.ID, int64(request.Owner), request.Target.BookID, request.Target.Generation + 1,
			request.Counts.AnalysisRuns, request.Counts.ReprocessingRuns},
		&counts.sessions, &counts.artifacts, &counts.revisions, &requestedAt)
	if err != nil {
		return recordCounts{}, time.Time{}, unavailable(err)
	}

	return counts, requestedAt, nil
}

func (s *Store) blockBook(ctx context.Context, request persistence.NewBookDeletion, requestedAt time.Time) error {
	target := request.Target
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_books SET status='DELETION_PENDING', deletion_generation=deletion_generation+1,
    updated_at=GREATEST(updated_at,$5), version=version+1
WHERE id=$1 AND owner_member_id=$2 AND account_id=$3
    AND deletion_generation=$4 AND status IN ('ACTIVE','ARCHIVED')`,
		target.BookID, int64(request.Owner), target.AccountID, target.Generation, requestedAt)
	if err != nil {
		return unavailable(err)
	}
	if updated != 1 {
		return bookdelete.ErrIntegrity
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deleted_resources (owner_member_id, target_type, target_id, deletion_request_id)
VALUES ($1, 'TRADING_BOOK', $2, $3)`, int64(request.Owner), target.BookID, request.ID)
	if err != nil {
		return unavailable(err)
	}

	return nil
}
