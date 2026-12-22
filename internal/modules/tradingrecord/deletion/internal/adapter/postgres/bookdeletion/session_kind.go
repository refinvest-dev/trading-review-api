package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewSession runs the execution steps of an ImportSession deletion. The lease's
// BookID is the Session's Book and the request target is the Session. Only the
// execution methods apply; ImportSession admission has its own store.
func NewSession(pool *pgxpool.Pool, scope *database.Scope) *Store {
	return &Store{pool: pool, scope: scope, kind: &sessionKind}
}

var sessionKind = kind{
	statements:  newStatements(sessionLeaseBinding, sessionExecutionCarrier, retainedSessionCheckpoint),
	claim:       claimSessionDeletion,
	lockRequest: lockSessionRequest,
	lockLive:    lockSessionScope,
	primaryRows: func(ctx context.Context, s *Store) (primaryRows, error) {
		return deletionworkset.SessionPrimary(ctx, s.pool, s.scope)
	},
	rootPresent: `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions b JOIN trading_deletion_requests r ON r.target_id=b.id
    WHERE r.id=$1)`,
	computeRuntime: computeRuntimeQuery(sessionLiveSessions, unresolvedSessionChildren,
		`n.import_session_id IN (SELECT id FROM live_sessions)`),
	temporaryCopies: temporaryCopiesQuery(sessionLiveSessions, unresolvedSessionChildren,
		`u.import_session_id IN (SELECT id FROM live_sessions)`),
	derivedEvidence: derivedEvidenceQuery(unresolvedSessionChildren, "", `s.session_id<>r.target_id`),
	rawEvidence:     rawEvidenceQuery(`c.import_session_id IN ` + purgeSessionIDs),
}

// The Book keeps its other Sessions, so only this request's Session is live work.
const sessionLiveSessions = `live_sessions AS (
    SELECT id, trading_book_id FROM trading_import_sessions WHERE owner_member_id=$4 AND trading_book_id=$3
        AND id=(SELECT target_id FROM trading_deletion_requests WHERE id=$1)
)`

const retainedSessionCheckpoint = retainedCheckpoint + `trading_import_sessions b WHERE b.id=r.target_id)`

const sessionLeaseBinding = `
    r.id=$1 AND r.owner_member_id=$2 AND r.deletion_generation=$4
    AND r.execution_lease_token=$7
    AND EXISTS (SELECT 1 FROM trading_deletion_session_tasks x
        JOIN trading_account_controls a ON a.account_id=x.account_id AND a.owner_member_id=r.owner_member_id
        WHERE x.request_id=r.id AND x.session_id=r.target_id AND x.book_id=$3 AND x.account_id=$8)`

// Legacy IMPORT_SUBTREE requests and requests without a workset are never
// claimed. Core finishes or recovers those before the handover.
const sessionExecutionCarrier = `
    r.target_type='TRADING_IMPORT_SESSION' AND r.requested_scope='IMPORT_SESSION_SUBTREE'
    AND r.execution_policy_version='DELETION_EXECUTION_V1'
    AND r.count_snapshot_status='REQUEST_TIME_SNAPSHOT' AND NOT r.legacy_coverage_unknown
    AND r.remediation_of IS NULL AND r.deletion_generation>0
    AND r.account_count=0 AND r.book_count=0 AND r.import_session_count=1
    AND EXISTS (SELECT 1 FROM trading_deletion_worksets w WHERE w.request_id=r.id)
    AND EXISTS (SELECT 1 FROM trading_reprocessing_session_deletion_worksets w
        WHERE w.request_id=r.id AND w.owner_member_id=r.owner_member_id AND w.session_id=r.target_id
          AND w.deletion_generation=r.deletion_generation AND w.run_count=r.reprocessing_run_count)
    AND EXISTS (SELECT 1 FROM trading_deleted_resources t
        WHERE t.owner_member_id=r.owner_member_id AND t.target_type=r.target_type AND t.target_id=r.target_id
          AND t.deletion_request_id=r.id)
    AND r.state IN ('REQUESTED','CANCELLING_JOBS','PURGING_PRIMARY','PURGING_OBJECTS')`

// A Book or Account deletion admitted later does not stop this request, so no
// parent state is required.
const claimSessionDeletion = `
WITH candidate AS (
    SELECT r.id,x.account_id,x.book_id FROM trading_deletion_requests r
    JOIN trading_deletion_session_tasks x ON x.request_id=r.id AND x.session_id=r.target_id
    JOIN trading_account_controls a ON a.account_id=x.account_id AND a.owner_member_id=r.owner_member_id
    WHERE ` + sessionExecutionCarrier + `
      AND (r.next_attempt_at<=statement_timestamp() OR ` + executionDeadline + `<=statement_timestamp())
      AND ((r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL)
        OR (r.execution_lease_token IS NOT NULL AND r.execution_lease_expires_at<=statement_timestamp()))
    ORDER BY r.next_attempt_at,r.requested_at,r.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED
)
UPDATE trading_deletion_requests r
SET execution_lease_token=gen_random_uuid(),
    execution_lease_expires_at=clock_timestamp() + $1::bigint * interval '1 millisecond'
FROM candidate
WHERE r.id=candidate.id
RETURNING r.id,r.owner_member_id,candidate.account_id,candidate.book_id,r.deletion_generation,r.version,r.state,
          r.execution_lease_token,r.execution_lease_expires_at`

const lockSessionRequest = `
SELECT r.id FROM trading_deletion_requests r
JOIN trading_deletion_session_tasks x ON x.request_id=r.id AND x.session_id=r.target_id
WHERE r.id=$1 AND r.owner_member_id=$2 AND r.target_type='TRADING_IMPORT_SESSION' AND x.book_id=$3
  AND r.deletion_generation=$4 AND x.account_id=$5
FOR UPDATE OF r,x`

// lockSessionScope locks Account, Book and Session in that order under the
// Account control. The parents may already be blocked by their own deletion.
func lockSessionScope(ctx context.Context, s *Store, lease bookdelete.Lease) (ident.AccountID, error) {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return 0, unavailable(err)
	}

	owner, parentID := ident.OwnerID(lease.OwnerID), ident.AccountID(lease.AccountID)
	locks := bookscope.New(s.pool, s.scope)
	parent, err := locks.LockAccountRow(ctx, owner, parentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrExecutionControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if _, err := account.Restore(parent); err != nil {
		return 0, bookdelete.ErrIntegrity
	}

	root, err := locks.LockBookRow(ctx, owner, ident.BookID(lease.BookID))
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrExecutionControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if root.AccountID != parentID || root.Venue != parent.Venue || root.ValidatePersistedMetadata() != nil {
		return 0, bookdelete.ErrIntegrity
	}

	var blocked bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT s.deletion_pending AND s.deletion_generation=r.deletion_generation
FROM trading_import_sessions s
JOIN trading_deletion_requests r ON r.target_id=s.id AND r.owner_member_id=s.owner_member_id
WHERE r.id=$1 AND s.owner_member_id=$2 AND s.trading_book_id=$3
FOR UPDATE OF s`, []any{lease.RequestID, lease.OwnerID, lease.BookID}, &blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrExecutionControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if !blocked {
		return 0, bookdelete.ErrExecutionControl
	}

	return parentID, nil
}
