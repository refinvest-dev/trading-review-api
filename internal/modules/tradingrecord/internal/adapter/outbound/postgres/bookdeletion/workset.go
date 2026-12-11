package bookdeletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) captureWorkset(ctx context.Context, request persistence.NewBookDeletion, expected recordCounts, requestedAt time.Time) error {
	var captured recordCounts
	err := s.scope.Scan(ctx, s.pool, captureBookRows,
		[]any{request.ID, int64(request.Owner), request.Target.BookID, request.Target.AccountID},
		&captured.sessions, &captured.artifacts, &captured.revisions)
	if err != nil {
		return unavailable(err)
	}
	if captured != expected {
		return bookdelete.ErrIntegrity
	}

	// Historical attempts and dispatch identities are needed even if their source rows are purged.
	if _, err := s.scope.Exec(ctx, s.pool, captureRuntime, request.ID); err != nil {
		return unavailable(err)
	}
	if _, err := s.scope.Exec(ctx, s.pool, captureDispatches, request.ID); err != nil {
		return unavailable(err)
	}
	if _, err := s.scope.Exec(ctx, s.pool, captureCopies, request.ID); err != nil {
		return unavailable(err)
	}

	// This marker identifies a stored Record workset. All absence checkpoints remain unset.
	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_worksets (request_id, captured_at) VALUES ($1,$2)`, request.ID, requestedAt)
	if err != nil {
		return unavailable(err)
	}

	return nil
}

const captureBookRows = `
WITH sessions AS (
    INSERT INTO trading_deletion_session_tasks (request_id, session_id, book_id, account_id)
    SELECT $1, id, trading_book_id, $4 FROM trading_import_sessions
    WHERE owner_member_id=$2 AND trading_book_id=$3
    RETURNING session_id, book_id
), artifacts AS (
    INSERT INTO trading_deletion_object_tasks (request_id, artifact_id, object_key, session_id, artifact_role)
    SELECT $1, a.id, a.object_key, s.session_id, a.artifact_role
    FROM trading_source_artifacts a JOIN sessions s ON s.session_id=a.import_session_id
    RETURNING artifact_id
), revisions AS (
    INSERT INTO trading_deletion_revision_tasks (request_id, revision_id)
    SELECT $1, v.id FROM trading_ledger_revisions v
    JOIN sessions s ON s.session_id=v.import_session_id AND s.book_id=v.trading_book_id
    RETURNING revision_id
)
SELECT (SELECT count(*) FROM sessions), (SELECT count(*) FROM artifacts), (SELECT count(*) FROM revisions)`

const captureRuntime = `
WITH runs AS (
    SELECT r.id, r.attempt_token, r.compute_job_id, r.deletion_generation AS source_generation, s.id AS session_id,
        GREATEST(r.deletion_generation,s.deletion_generation,b.deletion_generation,a.deletion_generation) AS current_generation
    FROM trading_deletion_session_tasks x
    JOIN trading_import_sessions s ON s.id=x.session_id
    JOIN trading_books b ON b.id=x.book_id
    JOIN trading_accounts a ON a.id=x.account_id
    JOIN trading_normalization_runs r ON r.import_session_id=s.id AND r.trading_book_id=b.id
        AND r.owner_member_id=s.owner_member_id
    WHERE x.request_id=$1
), attempts AS (
    SELECT r.id, r.attempt_token, r.compute_job_id, r.source_generation, r.current_generation, r.session_id, 0 AS priority
    FROM runs r
    UNION ALL
    SELECT r.id, a.attempt_token, a.compute_job_id, r.source_generation, r.current_generation, r.session_id, 1
    FROM runs r JOIN trading_normalization_attempts a ON a.run_id=r.id
)
INSERT INTO trading_deletion_runtime_tasks
    (request_id, run_id, attempt_token, compute_job_id, deletion_generation, current_deletion_generation, session_id)
SELECT DISTINCT ON (id, attempt_token)
    $1, id, attempt_token, compute_job_id, source_generation, current_generation, session_id
FROM attempts
ORDER BY id, attempt_token, (compute_job_id IS NULL), priority`

const captureDispatches = `
INSERT INTO trading_deletion_dispatch_tasks (request_id, dispatch_id, run_id, compute_key)
SELECT $1, d.id, d.run_id, d.compute_key FROM trading_normalization_dispatches d
WHERE EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks r WHERE r.request_id=$1 AND r.run_id=d.run_id)`

const captureCopies = `
INSERT INTO trading_deletion_copy_tasks (request_id, scope_type, scope_id, artifact_role)
` + worksetCopyScopes

const worksetCopyScopes = `
SELECT $1, 'SESSION', session_id::text, '' FROM trading_deletion_session_tasks WHERE request_id=$1
UNION
SELECT $1, 'RAW_SLOT', session_id::text, artifact_role FROM trading_deletion_object_tasks WHERE request_id=$1
UNION
SELECT $1, 'ARTIFACT', artifact_id::text, '' FROM trading_deletion_object_tasks WHERE request_id=$1
UNION
SELECT $1, 'RUN', run_id::text, '' FROM trading_deletion_runtime_tasks WHERE request_id=$1`
