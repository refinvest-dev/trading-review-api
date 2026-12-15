// Package artifactdeletion implements Raw-only admission and execution in the caller's transaction.
package artifactdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const operation = "deleteTradingSourceArtifact"

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

var _ persistence.RawArtifactDeletionStore = (*Store)(nil)

func New(pool *pgxpool.Pool, scope *database.Scope) *Store {
	return &Store{pool: pool, scope: scope}
}

func (s *Store) Claim(ctx context.Context, cmd artifactdelete.Command, fingerprint string) (persistence.RawArtifactDeletionClaim, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return persistence.RawArtifactDeletionClaim{}, err
	}

	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_idempotency (owner_member_id, operation_id, request_key, payload_fingerprint)
VALUES ($1,$2,$3,$4)
ON CONFLICT (owner_member_id,operation_id,request_key) DO NOTHING`, cmd.OwnerID, operation, cmd.Key, fingerprint)
	if err != nil {
		return persistence.RawArtifactDeletionClaim{}, storageError(err)
	}
	if count == 1 {
		return persistence.RawArtifactDeletionClaim{New: true}, nil
	}

	// A fresh READ COMMITTED statement sees the winning mapping after the unique-index wait.
	var claim persistence.RawArtifactDeletionClaim
	err = s.scope.Scan(ctx, s.pool, `
SELECT COALESCE(resource_id,0),payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 FOR UPDATE`,
		[]any{cmd.OwnerID, operation, cmd.Key}, &claim.RequestID, &claim.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.RawArtifactDeletionClaim{}, artifactdelete.ErrIntegrity
	}

	return claim, storageError(err)
}

func (s *Store) CompleteKey(ctx context.Context, cmd artifactdelete.Command, requestID int64) error {
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_idempotency SET resource_id=$4
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 AND resource_id IS NULL`,
		cmd.OwnerID, operation, cmd.Key, requestID)
	if err != nil {
		return storageError(err)
	}
	if count != 1 {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) LoadReceipt(ctx context.Context, cmd artifactdelete.Command, requestID int64) (artifactdelete.Receipt, error) {
	var r artifactdelete.Receipt
	err := s.scope.Scan(ctx, s.pool, `
SELECT r.id,r.target_id,r.deletion_generation,r.state,r.account_count,r.book_count,r.import_session_count,
       r.artifact_count,r.ledger_revision_count,r.analysis_run_count,r.reprocessing_run_count,
       COALESCE(r.count_snapshot_status,''),r.requested_at,r.revoked_at,r.updated_at,r.completed_at,r.failure_code,
       ARRAY(SELECT c.component FROM trading_deletion_checkpoints c WHERE c.request_id=r.id ORDER BY c.component)
FROM trading_deletion_requests r
WHERE r.id=$1 AND r.owner_member_id=$2 AND r.target_id=$3 AND r.target_type='TRADING_SOURCE_ARTIFACT'
      AND r.requested_scope='RAW_ONLY' AND r.remediation_of IS NULL
FOR KEY SHARE OF r`, []any{requestID, cmd.OwnerID, cmd.ArtifactID},
		&r.ID, &r.ArtifactID, &r.Generation, &r.State,
		&r.Affected.Accounts, &r.Affected.Books, &r.Affected.ImportSessions, &r.Affected.Artifacts,
		&r.Affected.LedgerRevisions, &r.Affected.AnalysisRuns, &r.Affected.ReprocessingRuns,
		&r.Affected.SnapshotStatus, &r.RequestedAt, &r.RevokedAt, &r.UpdatedAt,
		&r.CompletedAt, &r.FailureCode, &r.VerifiedComponents)
	if errors.Is(err, pgx.ErrNoRows) {
		return artifactdelete.Receipt{}, artifactdelete.ErrIntegrity
	}
	if err != nil {
		return artifactdelete.Receipt{}, storageError(err)
	}
	if r.Generation <= 0 || (r.Affected.SnapshotStatus == "REQUEST_TIME_SNAPSHOT" &&
		r.Affected != (artifactdelete.AffectedResources{Artifacts: 1, SnapshotStatus: "REQUEST_TIME_SNAPSHOT"})) {
		return artifactdelete.Receipt{}, artifactdelete.ErrIntegrity
	}

	return r, nil
}

func (s *Store) requireReadCommitted(ctx context.Context) error {
	var isolation string
	if err := s.scope.Scan(ctx, s.pool, "SHOW transaction_isolation", nil, &isolation); err != nil {
		return storageError(err)
	}
	if isolation != "read committed" {
		return artifactdelete.ErrUnavailable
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
			return artifactdelete.ErrConcurrent
		case "23502", "23503", "23505", "23514", "22003":
			return artifactdelete.ErrIntegrity
		}
	}

	return artifactdelete.ErrUnavailable
}
