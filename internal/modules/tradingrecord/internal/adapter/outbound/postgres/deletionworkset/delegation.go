package deletionworkset

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Delegated is the request-time amount a parent counts but leaves to Session requests.
type Delegated struct {
	Sessions  int64
	Artifacts int64
	Revisions int64
}

// DelegateBookSessions records the Sessions of the deleted Book that have their
// own unfinished request. The caller has blocked the Book, so no new Session
// request can join the list, and captures no work for the listed Sessions.
func DelegateBookSessions(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64) (Delegated, error) {
	return delegateSessions(ctx, pool, scope, singleBookIDs, requestID)
}

// DelegateInternalBookSessions does the same for the Books an Account request
// plans itself. An independent Book request already delegated its own Sessions.
func DelegateInternalBookSessions(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64) error {
	_, err := delegateSessions(ctx, pool, scope, internalBookIDs, requestID)
	return err
}

// Parent execution uses these with its request ID as $1. A delegated Session is
// left out of the live comparison, its admitted amounts are added to the
// captured ones, and its row must be gone before the parent goes on.
const (
	DelegatedSessionIDs = `(SELECT session_id FROM trading_deletion_delegated_sessions WHERE request_id=$1)`
	DelegatedSessions   = `(SELECT count(*) FROM trading_deletion_delegated_sessions WHERE request_id=$1)`
	DelegatedArtifacts  = `(SELECT COALESCE(sum(artifact_count),0)::bigint
    FROM trading_deletion_delegated_sessions WHERE request_id=$1)`
	DelegatedRevisions = `(SELECT COALESCE(sum(ledger_revision_count),0)::bigint
    FROM trading_deletion_delegated_sessions WHERE request_id=$1)`
	DelegatedSessionsRemoved = `NOT EXISTS (SELECT 1 FROM trading_deletion_delegated_sessions x
    JOIN trading_import_sessions s ON s.id=x.session_id WHERE x.request_id=$1)`
)

// NotDelegated uses the Session alias s and the parent request ID $1.
const NotDelegated = `NOT EXISTS (SELECT 1 FROM trading_deletion_delegated_sessions x
    WHERE x.request_id=$1 AND x.session_id=s.id)`

// Only a request the Session Worker will claim can be relied on: an original
// with its workset and tombstone. A request without them, such as one Core
// accepted and never started, leaves the Session with the parent. A FAILED
// request is still delegated because its remediation completes the same work.
const claimableSessionRequest = `
    d.target_type='TRADING_IMPORT_SESSION' AND d.requested_scope='IMPORT_SESSION_SUBTREE'
    AND d.remediation_of IS NULL AND d.state<>'COMPLETED' AND d.count_snapshot_status='REQUEST_TIME_SNAPSHOT'
    AND EXISTS (SELECT 1 FROM trading_deletion_worksets w WHERE w.request_id=d.id)
    AND EXISTS (SELECT 1 FROM trading_deletion_session_tasks t
        WHERE t.request_id=d.id AND t.session_id=s.id AND t.book_id=s.trading_book_id)
    AND EXISTS (SELECT 1 FROM trading_deleted_resources g WHERE g.owner_member_id=d.owner_member_id
        AND g.target_type=d.target_type AND g.target_id=d.target_id AND g.deletion_request_id=d.id)`

func delegateSessions(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, bookIDs string, requestID int64) (Delegated, error) {
	var delegated Delegated
	err := scope.Scan(ctx, pool, `
WITH delegated AS (
    INSERT INTO trading_deletion_delegated_sessions
        (request_id,session_id,book_id,session_request_id,session_generation,artifact_count,ledger_revision_count)
    SELECT parent.id,s.id,s.trading_book_id,d.id,d.deletion_generation,
        (SELECT count(*) FROM trading_source_artifacts a WHERE a.import_session_id=s.id),
        (SELECT count(*) FROM trading_ledger_revisions v
            WHERE v.import_session_id=s.id AND v.trading_book_id=s.trading_book_id)
    FROM trading_deletion_requests parent
    JOIN trading_import_sessions s ON s.owner_member_id=parent.owner_member_id
    JOIN trading_deletion_requests d ON d.owner_member_id=s.owner_member_id AND d.target_id=s.id
    WHERE parent.id=$1 AND s.trading_book_id IN `+bookIDs+` AND `+claimableSessionRequest+`
    RETURNING artifact_count,ledger_revision_count
)
SELECT count(*),COALESCE(sum(artifact_count),0)::bigint,COALESCE(sum(ledger_revision_count),0)::bigint FROM delegated`,
		[]any{requestID}, &delegated.Sessions, &delegated.Artifacts, &delegated.Revisions)

	return delegated, err
}
