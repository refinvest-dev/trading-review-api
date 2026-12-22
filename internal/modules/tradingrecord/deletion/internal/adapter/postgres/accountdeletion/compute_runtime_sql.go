package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"

// The scope is still live. A missing task cannot turn a Run into empty work,
// including a Run with an attempt or dispatch that arrived after admission.
const accountComputeRuntime = accountCancellationInventory + `,
captured_sessions AS (
    SELECT session_id,book_id,account_id FROM trading_deletion_session_tasks WHERE request_id=$1
), live_dispatches AS (
    SELECT d.id,d.run_id,d.compute_key FROM trading_normalization_dispatches d JOIN runs n ON n.id=d.run_id
), captured_dispatches AS (
    SELECT dispatch_id,run_id,compute_key FROM trading_deletion_dispatch_tasks WHERE request_id=$1
), runtime_proofs AS (
    SELECT run_id,verified_at FROM trading_deletion_runtime_tasks WHERE request_id=$1
), last_proof AS (
    SELECT max(verified_at) AS at, count(*) FILTER (WHERE verified_at IS NULL)=0 AS all_verified FROM runtime_proofs
), verified_independent AS (` + independentCheckpointCoverage + `),
unresolved_children AS (` + unresolvedAccountChildren + `)
SELECT w.captured_at=r.requested_at
       ` + originalAccountBooksMatch + `
       AND (EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1 AND b.independent_request_id IS NOT NULL)
           OR r.import_session_count=(SELECT count(*) FROM sessions)+` + deletionworkset.DelegatedSessions + `)
       AND NOT EXISTS (SELECT 1 FROM sessions WHERE owner_member_id<>$2 OR id<=0)
       AND NOT EXISTS (SELECT id,trading_book_id,$3::bigint FROM sessions EXCEPT SELECT * FROM captured_sessions)
       AND NOT EXISTS (SELECT * FROM captured_sessions EXCEPT SELECT id,trading_book_id,$3::bigint FROM sessions)
       ` + normalizationAttemptsMatch + `
       AND NOT EXISTS (SELECT * FROM live_dispatches EXCEPT SELECT * FROM captured_dispatches)
       AND NOT EXISTS (SELECT * FROM captured_dispatches EXCEPT SELECT * FROM live_dispatches)
       AND NOT EXISTS (SELECT 1 FROM runtime_proofs WHERE verified_at IS NOT NULL
           AND (NOT isfinite(verified_at) OR verified_at NOT BETWEEN w.captured_at AND LEAST(r.updated_at,statement_timestamp())))
       AND NOT EXISTS (SELECT 1 FROM runtime_proofs GROUP BY run_id HAVING count(DISTINCT verified_at)>1
           OR (count(verified_at)>0 AND count(verified_at)<count(*))),
       p.all_verified ` + accountCancellationDependenciesClear + `,
       c.verified_at IS NOT NULL,
       (c.verified_at IS NULL OR (isfinite(c.verified_at)
           AND c.verified_at BETWEEN GREATEST(w.captured_at,p.at) AND LEAST(r.updated_at,statement_timestamp())
           ` + checkpointCoversIndependentBooks + `))
FROM trading_deletion_requests r
JOIN trading_deletion_worksets w ON w.request_id=r.id
CROSS JOIN last_proof p
LEFT JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component=$5
WHERE r.id=$1`
