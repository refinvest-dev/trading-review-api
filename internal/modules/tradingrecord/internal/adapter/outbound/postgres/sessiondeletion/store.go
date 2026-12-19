// Package sessiondeletion stores ImportSession deletion admission in the caller's transaction.
package sessiondeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const operation = "deleteTradingImportSession"

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

var _ persistence.SessionDeletionStore = (*Store)(nil)

func New(pool *pgxpool.Pool, scope *database.Scope) *Store {
	return &Store{pool: pool, scope: scope}
}

func (s *Store) Claim(ctx context.Context, cmd sessiondelete.Command, fingerprint string) (persistence.SessionDeletionClaim, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return persistence.SessionDeletionClaim{}, err
	}

	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_idempotency (owner_member_id,operation_id,request_key,payload_fingerprint)
VALUES ($1,$2,$3,$4)
ON CONFLICT (owner_member_id,operation_id,request_key) DO NOTHING`, cmd.OwnerID, operation, cmd.Key, fingerprint)
	if err != nil {
		return persistence.SessionDeletionClaim{}, storageError(err)
	}
	if count == 1 {
		return persistence.SessionDeletionClaim{New: true}, nil
	}

	// A fresh READ COMMITTED statement sees the winning mapping after the unique-index wait.
	var claim persistence.SessionDeletionClaim
	err = s.scope.Scan(ctx, s.pool, `
SELECT COALESCE(resource_id,0),payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 FOR UPDATE`,
		[]any{cmd.OwnerID, operation, cmd.Key}, &claim.RequestID, &claim.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.SessionDeletionClaim{}, sessiondelete.ErrIntegrity
	}

	return claim, storageError(err)
}

func (s *Store) CompleteKey(ctx context.Context, cmd sessiondelete.Command, requestID int64) error {
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_idempotency SET resource_id=$4
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 AND resource_id IS NULL`,
		cmd.OwnerID, operation, cmd.Key, requestID)
	if err != nil {
		return storageError(err)
	}
	if count != 1 {
		return sessiondelete.ErrIntegrity
	}

	return nil
}

func (s *Store) FindOriginal(ctx context.Context, cmd sessiondelete.Command) (int64, error) {
	var id int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT id FROM trading_deletion_requests
WHERE owner_member_id=$1 AND target_type='TRADING_IMPORT_SESSION' AND target_id=$2 AND remediation_of IS NULL`,
		[]any{cmd.OwnerID, cmd.SessionID}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, storageError(err)
	}
	if id <= 0 {
		return 0, sessiondelete.ErrIntegrity
	}

	return id, nil
}

func (s *Store) LoadByID(ctx context.Context, ownerID, requestID int64) (persistence.SessionDeletionReceipt, error) {
	var r persistence.SessionDeletionReceipt
	// A single statement keeps progress and the request's immutable receipt in one snapshot.
	err := s.scope.Scan(ctx, s.pool, `
SELECT r.id,r.owner_member_id,r.target_type,r.target_id,r.requested_scope,r.deletion_generation,r.state,
       r.account_count,r.book_count,r.import_session_count,r.artifact_count,
       r.ledger_revision_count,r.analysis_run_count,r.reprocessing_run_count,COALESCE(r.count_snapshot_status,''),
       r.revoked_at,r.requested_at,r.updated_at,r.backup_purge_due_at,r.completed_at,r.failure_code,
       ARRAY(SELECT c.component FROM trading_deletion_checkpoints c WHERE c.request_id=r.id ORDER BY c.component),
       NOT EXISTS (
           SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id
           AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at)
       )
FROM trading_deletion_requests r
WHERE r.id=$1 AND r.owner_member_id=$2 AND r.remediation_of IS NULL`, []any{requestID, ownerID},
		&r.ID, &r.OwnerID, &r.TargetType, &r.SessionID, &r.RequestedScope, &r.Generation, &r.State,
		&r.Affected.Accounts, &r.Affected.Books, &r.Affected.ImportSessions, &r.Affected.Artifacts,
		&r.Affected.LedgerRevisions, &r.Affected.AnalysisRuns, &r.Affected.ReprocessingRuns, &r.Affected.SnapshotStatus,
		&r.RevokedAt, &r.RequestedAt, &r.UpdatedAt, &r.BackupPurgeDueAt, &r.CompletedAt, &r.FailureCode,
		&r.VerifiedComponents, &r.CheckpointsValid,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.SessionDeletionReceipt{}, sessiondelete.ErrNotFound
	}
	if err != nil {
		return persistence.SessionDeletionReceipt{}, storageError(err)
	}

	return r, nil
}

func (s *Store) requireReadCommitted(ctx context.Context) error {
	var readCommitted bool
	err := s.scope.Scan(ctx, s.pool, "SELECT current_setting('transaction_isolation')='read committed'", nil, &readCommitted)
	if err != nil {
		return storageError(err)
	}
	if !readCommitted {
		return sessiondelete.ErrUnavailable
	}

	return nil
}

func storageError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}

	var server *pgconn.PgError
	if errors.As(err, &server) {
		switch server.Code {
		case "40001", "40P01":
			return sessiondelete.ErrConcurrent
		case "23502", "23503", "23505", "23514", "22003":
			return sessiondelete.ErrIntegrity
		}
	}

	return sessiondelete.ErrUnavailable
}
