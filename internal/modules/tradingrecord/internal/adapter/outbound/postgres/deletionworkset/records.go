// Package deletionworkset saves the Record tasks shared by deletion admissions.
package deletionworkset

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Save captures runtime and copy identities from the already frozen Session workset.
func Save(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64, requestedAt time.Time) error {
	for _, query := range []string{captureRuntime, captureDispatches, captureCopies} {
		if _, err := scope.Exec(ctx, pool, query, requestID); err != nil {
			return err
		}
	}

	_, err := scope.Exec(ctx, pool, `
INSERT INTO trading_deletion_worksets (request_id,captured_at) VALUES ($1,$2)`, requestID, requestedAt)
	return err
}

const captureRuntime = `
WITH runs AS (
    SELECT r.id, r.attempt_token, r.compute_job_id, r.deletion_generation AS source_generation, s.id AS session_id,
        CASE WHEN q.target_type IN ('TRADING_ACCOUNT','TRADING_IMPORT_SESSION') THEN q.deletion_generation
             ELSE GREATEST(r.deletion_generation,s.deletion_generation,b.deletion_generation,a.deletion_generation)
        END AS current_generation
    FROM trading_deletion_session_tasks x
    JOIN trading_deletion_requests q ON q.id=x.request_id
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
` + CopyScopes

const CopyScopes = `
SELECT $1, 'SESSION', session_id::text, '' FROM trading_deletion_session_tasks WHERE request_id=$1
UNION
SELECT $1, 'RAW_SLOT', session_id::text, artifact_role FROM trading_deletion_object_tasks WHERE request_id=$1
UNION
SELECT $1, 'ARTIFACT', artifact_id::text, '' FROM trading_deletion_object_tasks WHERE request_id=$1
UNION
SELECT $1, 'RUN', run_id::text, '' FROM trading_deletion_runtime_tasks WHERE request_id=$1`
