package bookdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"

// Verify the fixed workset against the rows that still exist under Book Guard.
// Compute receipts are scoped to the Run and cover every captured attempt.
var computeRuntimeEvidence = computeRuntimeQuery(bookLiveSessions, unresolvedBookChildren,
	`(n.trading_book_id=$3 OR n.import_session_id IN (SELECT id FROM live_sessions))`)

// computeRuntimeQuery takes the live Sessions of the scope, its unfinished
// child requests and the predicate that finds the scope's Runs.
func computeRuntimeQuery(liveSessions, unresolvedChildren, runScope string) string {
	return `
WITH ` + liveSessions + `, ` + bookNormalizationAttempts + `,
live_dispatches AS (
    SELECT d.id, d.run_id, d.compute_key
    FROM trading_normalization_dispatches d JOIN live_runs n ON n.id=d.run_id
), captured_dispatches AS (
    SELECT dispatch_id, run_id, compute_key FROM trading_deletion_dispatch_tasks WHERE request_id=$1
), proof_summary AS (
    SELECT count(*) FILTER (WHERE t.verified_at IS NULL)=0 AS all_verified,
           max(t.verified_at) FILTER (WHERE isfinite(t.verified_at)) AS latest
    FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1
), ` + unresolvedChildren + `
SELECT (isfinite(w.captured_at) AND w.captured_at=r.requested_at
        AND r.analysis_run_count>=0 AND r.reprocessing_run_count>=0
        AND r.import_session_count=(SELECT count(*) FROM live_sessions)+` + deletionworkset.DelegatedSessions + `
        AND r.import_session_count=(SELECT count(*) FROM trading_deletion_session_tasks WHERE request_id=$1)
            +` + deletionworkset.DelegatedSessions + `
        AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks t
            LEFT JOIN live_sessions s ON s.id=t.session_id WHERE t.request_id=$1
                AND (s.id IS NULL OR t.account_id<>$2 OR t.book_id<>$3))
        AND NOT EXISTS (SELECT 1 FROM trading_normalization_runs n
            WHERE ` + runScope + `
                AND n.import_session_id NOT IN ` + deletionworkset.DelegatedSessionIDs + `
                AND NOT EXISTS (SELECT 1 FROM live_runs l WHERE l.id=n.id))
        AND NOT EXISTS (SELECT * FROM live_attempts EXCEPT SELECT * FROM captured_attempts)
        AND NOT EXISTS (SELECT * FROM captured_attempts EXCEPT SELECT * FROM live_attempts)
        AND NOT EXISTS (SELECT * FROM live_dispatches EXCEPT SELECT * FROM captured_dispatches)
        AND NOT EXISTS (SELECT * FROM captured_dispatches EXCEPT SELECT * FROM live_dispatches)
        AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1
            AND (t.deletion_generation<0 OR t.session_id IS NULL
                 OR t.run_id='00000000-0000-0000-0000-000000000000'
                 OR t.attempt_token='00000000-0000-0000-0000-000000000000'
                 OR (t.verified_at IS NOT NULL
                     AND (NOT isfinite(t.verified_at) OR t.verified_at<w.captured_at OR t.verified_at>r.updated_at))))
        AND (c.verified_at IS NULL OR (isfinite(c.verified_at) AND c.verified_at<=r.updated_at))),
       proofs.all_verified AND r.analysis_run_count=0 AND r.reprocessing_run_count=0
           AND NOT EXISTS (SELECT 1 FROM unresolved_children) AND ` + deletionworkset.DelegatedSessionsRemoved + `,
       GREATEST(CASE WHEN isfinite(w.captured_at) THEN w.captured_at ELSE statement_timestamp() END, proofs.latest),
       CASE WHEN isfinite(c.verified_at) THEN c.verified_at END
FROM trading_deletion_requests r
JOIN trading_deletion_worksets w ON w.request_id=r.id
LEFT JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component='COMPUTE_RUNTIME'
CROSS JOIN proof_summary proofs
WHERE r.id=$1`
}
