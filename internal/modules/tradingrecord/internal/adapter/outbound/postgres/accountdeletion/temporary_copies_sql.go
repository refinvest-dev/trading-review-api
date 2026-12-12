package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

const nextInternalCopy = temporaryInventory + `,
ready_copies(kind,id,role,session_id,artifact_id,artifact_role,object_key) AS (
    SELECT 'RUN',n.id::text,'',0,0,'',''
    FROM runs n JOIN trading_deletion_copy_tasks c ON c.request_id=$1
        AND c.scope_type='RUN' AND c.scope_id=n.id::text AND c.verified_at IS NULL
    WHERE n.trading_book_id=$5 AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t
        WHERE t.request_id=$1 AND t.run_id=n.id AND t.verified_at IS NULL)
    UNION ALL
    SELECT 'SESSION',s.id::text,'',s.id,0,'',''
    FROM sessions s JOIN trading_deletion_copy_tasks c ON c.request_id=$1
        AND c.scope_type='SESSION' AND c.scope_id=s.id::text AND c.verified_at IS NULL
    WHERE s.trading_book_id=$5
        AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.import_session_id=s.id)
    UNION ALL
    SELECT p.kind,p.scope_id,p.role,p.import_session_id,p.artifact_id,p.artifact_role,COALESCE(p.object_key,'')
    FROM artifact_targets p JOIN trading_deletion_copy_tasks c ON c.request_id=$1 AND c.scope_type=p.kind
        AND c.scope_id=p.scope_id AND c.artifact_role=p.role AND c.verified_at IS NULL
    WHERE p.trading_book_id=$5 AND ` + deletionworkset.ArtifactWorkspaceUnreferenced + `
      AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.import_session_id=p.import_session_id)
      AND EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1
          AND c.scope_type='SESSION' AND c.scope_id=p.import_session_id::text AND c.artifact_role='' AND c.verified_at IS NOT NULL)
      AND (p.kind='RAW_SLOT' OR EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1
          AND c.scope_type='RAW_SLOT' AND c.scope_id=p.import_session_id::text AND c.artifact_role=p.artifact_role
          AND c.verified_at IS NOT NULL))
    UNION ALL
    SELECT 'REVISION',v.id::text,'',0,0,'',''
    FROM revisions v JOIN trading_deletion_revision_tasks t ON t.request_id=$1
        AND t.revision_id=v.id AND t.verified_at IS NULL
    WHERE v.trading_book_id=$5
), next_copy AS (
    SELECT * FROM ready_copies
    ORDER BY array_position(ARRAY['RUN','SESSION','RAW_SLOT','ARTIFACT','REVISION'],kind),id,role LIMIT 1
)
SELECT i.valid,COALESCE(c.kind,''),COALESCE(c.id,''),COALESCE(c.role,''),COALESCE(c.session_id,0),
       COALESCE(c.artifact_id,0),COALESCE(c.artifact_role,''),COALESCE(c.object_key,'')
FROM inventory_check i LEFT JOIN next_copy c ON TRUE`

// Use only the exact independent receipt already verified under the Account
// scope. The final purge still needs to revalidate the retained Book evidence.
const independentCopyCoverage = `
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
JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component='TEMPORARY_COPIES'
    AND isfinite(c.verified_at) AND c.verified_at BETWEEN r.requested_at AND r.completed_at
WHERE b.request_id=$1 AND NOT b.requires_recovery AND isfinite(e.verified_at)
    AND e.verified_at BETWEEN r.completed_at AND statement_timestamp()
    AND NOT EXISTS (SELECT 1 FROM trading_books current WHERE current.id=b.book_id)`

const unresolvedAccountCopyChildren = `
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
          <> CASE WHEN d.target_type='TRADING_SOURCE_ARTIFACT' THEN 4 ELSE 6 END)`

const accountTemporaryCopies = temporaryInventory + `,
verified_independent AS (` + independentCopyCoverage + `),
unresolved_children AS (` + unresolvedAccountCopyChildren + `),
last_proof AS (
    SELECT max(verified_at) AS at, count(*) FILTER (WHERE verified_at IS NULL)=0 AS all_verified FROM item_proofs
)
SELECT i.valid
       AND r.book_count=(SELECT count(*) FROM trading_account_deletion_books b WHERE b.request_id=$1 AND b.live_at_admission)
       AND NOT EXISTS (SELECT 1 FROM trading_books b WHERE b.owner_member_id=$2 AND b.account_id=$3
           AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_books w
               WHERE w.request_id=$1 AND w.book_id=b.id AND w.live_at_admission))
       AND (EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1 AND b.independent_request_id IS NOT NULL)
           OR (r.import_session_count=(SELECT count(*) FROM sessions) AND r.artifact_count=(SELECT count(*) FROM artifacts)
               AND r.ledger_revision_count=(SELECT count(*) FROM revisions))),
       p.all_verified AND i.legacy_copies_verified_at IS NOT NULL
       AND r.analysis_run_count=0 AND r.reprocessing_run_count=0
       AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_unresolved_books WHERE request_id=$1)
       AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1
           AND b.book_id NOT IN (SELECT id FROM internal_books UNION ALL SELECT book_id FROM verified_independent))
       AND NOT EXISTS (SELECT 1 FROM unresolved_children)
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u
           WHERE u.trading_book_id IN (SELECT book_id FROM trading_account_deletion_books WHERE request_id=$1)
              OR u.import_session_id IN (SELECT id FROM sessions))
       AND NOT EXISTS (SELECT 1 FROM artifact_targets p WHERE NOT (` + deletionworkset.ArtifactWorkspaceUnreferenced + `)),
       c.verified_at IS NOT NULL,
       (c.verified_at IS NULL OR (isfinite(c.verified_at)
           AND c.verified_at BETWEEN GREATEST(r.requested_at,p.at,i.legacy_copies_verified_at) AND r.updated_at
           AND c.verified_at >= COALESCE((SELECT max(e.verified_at) FROM trading_account_deletion_book_proofs e
               JOIN verified_independent b ON b.book_id=e.book_id AND e.request_id=$1),r.requested_at)))
FROM trading_deletion_requests r CROSS JOIN inventory_check i CROSS JOIN last_proof p
LEFT JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component='TEMPORARY_COPIES'
WHERE r.id=$1`
