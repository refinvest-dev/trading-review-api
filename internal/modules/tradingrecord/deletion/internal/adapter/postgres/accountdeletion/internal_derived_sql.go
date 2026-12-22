package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"

// The live inventory is gone. Check the retained tasks against their capture,
// cancellation checkpoints, and the exact set of internal Books already purged.
const internalDerivedEvidence = `
WITH internal_books AS (
    SELECT book_id AS id,verified_at FROM trading_account_deletion_book_primary WHERE request_id=$1
), expected_copies(request_id,scope_type,scope_id,artifact_role) AS (
` + deletionworkset.CopyScopes + `
), captured_copies AS (
    SELECT request_id,scope_type,scope_id,artifact_role FROM trading_deletion_copy_tasks WHERE request_id=$1
), copy_proofs AS (
    SELECT verified_at FROM trading_deletion_copy_tasks WHERE request_id=$1
    UNION ALL SELECT verified_at FROM trading_deletion_revision_tasks WHERE request_id=$1
    UNION ALL SELECT legacy_copies_verified_at FROM trading_deletion_worksets WHERE request_id=$1
), runtime_proofs AS (
    SELECT run_id,session_id,attempt_token,deletion_generation,current_deletion_generation,verified_at
    FROM trading_deletion_runtime_tasks WHERE request_id=$1
), unresolved_children AS (` + unresolvedAccountChildren + `)
SELECT r.analysis_run_count=0 AND r.reprocessing_run_count=0
       AND isfinite(w.captured_at) AND w.captured_at=r.requested_at
       AND (EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1
                    AND b.live_at_admission AND b.independent_request_id IS NOT NULL)
            OR (r.import_session_count=(SELECT count(*) FROM trading_deletion_session_tasks WHERE request_id=$1)
                    +` + deletionworkset.DelegatedSessions + `
                AND r.artifact_count=(SELECT count(*) FROM trading_deletion_object_tasks WHERE request_id=$1)
                    +` + deletionworkset.DelegatedArtifacts + `
                AND r.ledger_revision_count=(SELECT count(*) FROM trading_deletion_revision_tasks WHERE request_id=$1)
                    +` + deletionworkset.DelegatedRevisions + `))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks s WHERE s.request_id=$1 AND s.session_id<=0)
       AND NOT EXISTS (SELECT * FROM expected_copies EXCEPT SELECT * FROM captured_copies)
       AND NOT EXISTS (SELECT * FROM captured_copies EXCEPT SELECT * FROM expected_copies)
       AND NOT EXISTS (SELECT 1 FROM copy_proofs f
           WHERE f.verified_at IS NULL OR NOT isfinite(f.verified_at)
               OR f.verified_at NOT BETWEEN w.captured_at AND copies.verified_at)
       AND NOT EXISTS (SELECT 1 FROM runtime_proofs t
           WHERE t.verified_at IS NULL OR NOT isfinite(t.verified_at)
               OR t.verified_at NOT BETWEEN w.captured_at AND runtime.verified_at
               OR t.run_id='00000000-0000-0000-0000-000000000000'
               OR t.attempt_token='00000000-0000-0000-0000-000000000000'
               OR t.deletion_generation<0 OR t.current_deletion_generation IS DISTINCT FROM $3
               OR NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks s
                   WHERE s.request_id=$1 AND s.session_id=t.session_id))
       AND NOT EXISTS (SELECT 1 FROM runtime_proofs GROUP BY run_id HAVING count(DISTINCT verified_at)>1)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_dispatch_tasks d WHERE d.request_id=$1
           AND NOT EXISTS (SELECT 1 FROM runtime_proofs t WHERE t.run_id=d.run_id))
       AND (d.request_id IS NULL OR (isfinite(d.verified_at)
           AND d.verified_at BETWEEN (SELECT max(verified_at) FROM internal_books)
               AND LEAST(r.updated_at,statement_timestamp()))),
       NOT EXISTS (SELECT 1 FROM unresolved_children)
       AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_unresolved_books WHERE request_id=$1)
       AND ` + deletionworkset.DelegatedSessionsRemoved + `,
       d.request_id IS NOT NULL
FROM trading_deletion_requests r
JOIN trading_deletion_worksets w ON w.request_id=r.id
JOIN trading_deletion_checkpoints copies ON copies.request_id=r.id AND copies.component='TEMPORARY_COPIES'
JOIN trading_deletion_checkpoints runtime ON runtime.request_id=r.id AND runtime.component='COMPUTE_RUNTIME'
LEFT JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
WHERE r.id=$1`

const recordInternalDerived = `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
SELECT $1,'DERIVED_RESULTS',$2
WHERE $2 >= (SELECT max(verified_at) FROM trading_account_deletion_book_primary WHERE request_id=$1)`
