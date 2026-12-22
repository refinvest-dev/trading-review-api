package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"

// Shared by cancellation checkpoints before primary removal. Parameters are
// request, owner, Account, Account generation and the checkpoint component.
const accountCancellationInventory = `
WITH internal_books AS (
    SELECT b.id FROM trading_account_deletion_books w JOIN trading_books b ON b.id=w.book_id
    WHERE ` + internalBookAuthority + `
), sessions AS (
    SELECT s.id,s.trading_book_id,s.owner_member_id FROM trading_import_sessions s
    JOIN internal_books b ON b.id=s.trading_book_id
    WHERE s.id NOT IN ` + deletionworkset.DelegatedSessionIDs + `
), runs AS (
    SELECT n.id,n.import_session_id,n.trading_book_id,n.owner_member_id,n.attempt_token,n.deletion_generation
    FROM trading_normalization_runs n
    WHERE (n.trading_book_id IN (SELECT id FROM internal_books) OR n.import_session_id IN (SELECT id FROM sessions))
        AND n.import_session_id NOT IN ` + deletionworkset.DelegatedSessionIDs + `
), attempts AS (
    SELECT id,import_session_id,attempt_token,deletion_generation FROM runs
    UNION
    SELECT n.id,n.import_session_id,a.attempt_token,n.deletion_generation
    FROM trading_normalization_attempts a JOIN runs n ON a.run_id=n.id
), captured_attempts AS (
    SELECT run_id,session_id,attempt_token,deletion_generation FROM trading_deletion_runtime_tasks WHERE request_id=$1
)`

const normalizationAttemptsMatch = `
       AND NOT EXISTS (SELECT 1 FROM runs n LEFT JOIN sessions s ON s.id=n.import_session_id
           WHERE s.trading_book_id IS DISTINCT FROM n.trading_book_id OR n.owner_member_id<>$2 OR n.deletion_generation<0
             OR n.id='00000000-0000-0000-0000-000000000000')
       AND NOT EXISTS (SELECT * FROM attempts EXCEPT SELECT * FROM captured_attempts)
       AND NOT EXISTS (SELECT * FROM captured_attempts EXCEPT SELECT * FROM attempts)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1
           AND (t.current_deletion_generation IS DISTINCT FROM $4
             OR t.attempt_token='00000000-0000-0000-0000-000000000000'))
`

// Use only the exact independent receipt already verified under the Account
// scope. The final purge still needs to revalidate the retained Book evidence.
const independentCheckpointCoverage = `
SELECT b.book_id FROM trading_account_deletion_books b
JOIN trading_account_deletion_book_proofs e ON e.request_id=b.request_id AND e.book_id=b.book_id
    AND e.account_generation=$4 AND e.book_request_id=b.independent_request_id AND e.book_generation=b.book_generation
JOIN trading_deletion_requests r ON r.id=e.book_request_id AND r.owner_member_id=$2 AND r.target_id=b.book_id
    AND ` + originalBookRequest + ` AND r.deletion_generation=b.book_generation AND r.state='COMPLETED'
    AND r.version=e.book_version AND r.completed_at=e.book_completed_at
JOIN trading_book_deletion_parents p ON p.request_id=r.id AND p.owner_member_id=$2 AND p.account_id=$3
    AND p.book_id=b.book_id AND p.deletion_generation=b.book_generation
JOIN trading_deleted_resources t ON t.target_type=r.target_type AND t.target_id=b.book_id
    AND t.owner_member_id=$2 AND t.deletion_request_id=r.id
JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component=$5
    AND isfinite(c.verified_at) AND c.verified_at BETWEEN r.requested_at AND r.completed_at
WHERE b.request_id=$1 AND NOT b.requires_recovery AND isfinite(e.verified_at)
    AND e.verified_at BETWEEN r.completed_at AND statement_timestamp()
    AND NOT EXISTS (SELECT 1 FROM trading_books current WHERE current.id=b.book_id)`

const unresolvedAccountChildren = `
SELECT d.id FROM trading_deletion_requests d
LEFT JOIN trading_source_artifacts a ON d.target_type='TRADING_SOURCE_ARTIFACT' AND a.id=d.target_id
LEFT JOIN trading_import_sessions s ON s.owner_member_id=d.owner_member_id
    AND s.id=CASE WHEN d.target_type='TRADING_IMPORT_SESSION' THEN d.target_id ELSE a.import_session_id END
WHERE d.owner_member_id=$2 AND d.target_type IN ('TRADING_IMPORT_SESSION','TRADING_SOURCE_ARTIFACT')
  AND (s.trading_book_id IN (SELECT id FROM internal_books)
       OR EXISTS (SELECT 1 FROM trading_deletion_session_tasks t
           JOIN internal_books b ON b.id=t.book_id WHERE t.request_id=d.id)
       OR (s.id IS NULL AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks t WHERE t.request_id=d.id)))
  AND (d.state<>'COMPLETED' OR d.completed_at IS NULL OR NOT isfinite(d.completed_at)
       OR d.completed_at NOT BETWEEN d.requested_at AND d.updated_at OR d.legacy_coverage_unknown
       OR (SELECT count(*) FROM trading_deletion_checkpoints c
           WHERE c.request_id=d.id AND c.verified_at BETWEEN d.requested_at AND d.completed_at
             AND (c.component IN ('RAW_OBJECTS','RAW_KEYS','TEMPORARY_COPIES','COMPUTE_RUNTIME')
                  OR (d.target_type='TRADING_IMPORT_SESSION' AND c.component IN ('PRIMARY_DATA','DERIVED_RESULTS'))))
          <> CASE WHEN d.target_type='TRADING_SOURCE_ARTIFACT' THEN 4 ELSE 6 END)
  AND NOT (d.state='FAILED' AND d.requested_scope IN ('RAW_ONLY','IMPORT_SESSION_SUBTREE') AND EXISTS (
       SELECT 1 FROM trading_deletion_requests fix
       WHERE fix.remediation_of=d.id AND fix.owner_member_id=d.owner_member_id
         AND fix.requested_scope=d.requested_scope AND fix.target_type=d.target_type
         AND fix.target_id=d.target_id AND fix.deletion_generation=d.deletion_generation
         AND fix.state='COMPLETED' AND fix.completed_at IS NOT NULL AND isfinite(fix.completed_at)
         AND fix.completed_at BETWEEN fix.requested_at AND fix.updated_at AND NOT fix.legacy_coverage_unknown
         AND (SELECT count(*) FROM trading_deletion_checkpoints c
              WHERE c.request_id=fix.id AND c.verified_at BETWEEN fix.requested_at AND fix.completed_at
                AND (c.component IN ('RAW_OBJECTS','RAW_KEYS','TEMPORARY_COPIES','COMPUTE_RUNTIME')
                     OR (fix.target_type='TRADING_IMPORT_SESSION' AND c.component IN ('PRIMARY_DATA','DERIVED_RESULTS'))))
             = CASE WHEN fix.target_type='TRADING_SOURCE_ARTIFACT' THEN 4 ELSE 6 END))`

const originalAccountBooksMatch = `
       AND r.book_count=(SELECT count(*) FROM trading_account_deletion_books b WHERE b.request_id=$1 AND b.live_at_admission)
       AND NOT EXISTS (SELECT 1 FROM trading_books b WHERE b.owner_member_id=$2 AND b.account_id=$3
           AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_books w
               WHERE w.request_id=$1 AND w.book_id=b.id AND w.live_at_admission))
`

const accountCancellationDependenciesClear = `
    AND r.analysis_run_count=0 AND r.reprocessing_run_count=0
    AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_unresolved_books WHERE request_id=$1)
    AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1
        AND b.book_id NOT IN (SELECT id FROM internal_books UNION ALL SELECT book_id FROM verified_independent))
    AND NOT EXISTS (SELECT 1 FROM unresolved_children) AND ` + deletionworkset.DelegatedSessionsRemoved + `
`

const checkpointCoversIndependentBooks = `
           AND c.verified_at >= COALESCE((SELECT max(e.verified_at) FROM trading_account_deletion_book_proofs e
               JOIN verified_independent b ON b.book_id=e.book_id AND e.request_id=$1),r.requested_at)`
