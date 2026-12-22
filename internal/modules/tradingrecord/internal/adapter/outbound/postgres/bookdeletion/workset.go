package bookdeletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence/deletion"
)

func (s *Store) captureWorkset(ctx context.Context, request deletion.NewBookDeletion, expected recordCounts, requestedAt time.Time) error {
	// Sessions with their own unfinished request stay counted in this request,
	// while their work stays with that request.
	delegated, err := deletionworkset.DelegateBookSessions(ctx, s.pool, s.scope, request.ID)
	if err != nil {
		return unavailable(err)
	}

	var captured recordCounts
	err = s.scope.Scan(ctx, s.pool, captureBookRows,
		[]any{request.ID, int64(request.Owner), request.Target.BookID, request.Target.AccountID},
		&captured.sessions, &captured.artifacts, &captured.revisions)
	if err != nil {
		return unavailable(err)
	}
	captured.sessions += delegated.Sessions
	captured.artifacts += delegated.Artifacts
	captured.revisions += delegated.Revisions
	if captured != expected {
		return bookdelete.ErrIntegrity
	}

	if err := deletionworkset.Save(ctx, s.pool, s.scope, request.ID, requestedAt); err != nil {
		return unavailable(err)
	}

	return nil
}

const captureBookRows = `
WITH sessions AS (
    INSERT INTO trading_deletion_session_tasks (request_id, session_id, book_id, account_id)
    SELECT $1, s.id, s.trading_book_id, $4 FROM trading_import_sessions s
    WHERE s.owner_member_id=$2 AND s.trading_book_id=$3 AND ` + deletionworkset.NotDelegated + `
    RETURNING session_id, book_id
), artifacts AS (
    INSERT INTO trading_deletion_object_tasks (request_id, artifact_id, object_key, session_id, artifact_role, verified_at)
    SELECT $1, a.id, a.object_key, s.session_id, a.artifact_role,` + deletionworkset.RawVerifiedAtAdmission + `
    FROM trading_source_artifacts a JOIN sessions s ON s.session_id=a.import_session_id
    JOIN trading_deletion_requests q ON q.id=$1
    RETURNING artifact_id
), revisions AS (
    INSERT INTO trading_deletion_revision_tasks (request_id, revision_id)
    SELECT $1, v.id FROM trading_ledger_revisions v
    JOIN sessions s ON s.session_id=v.import_session_id AND s.book_id=v.trading_book_id
    RETURNING revision_id
)
SELECT (SELECT count(*) FROM sessions), (SELECT count(*) FROM artifacts), (SELECT count(*) FROM revisions)`
