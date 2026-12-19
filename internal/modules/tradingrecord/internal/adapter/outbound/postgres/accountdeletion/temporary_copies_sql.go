package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

const internalReadyCopies = `,
ready_copies(book_id,kind,id,role,session_id,artifact_id,artifact_role,object_key) AS (
    SELECT n.trading_book_id,'RUN',n.id::text,'',0,0,'',''
    FROM runs n JOIN trading_deletion_copy_tasks c ON c.request_id=$1
        AND c.scope_type='RUN' AND c.scope_id=n.id::text AND c.verified_at IS NULL
    WHERE NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t
        WHERE t.request_id=$1 AND t.run_id=n.id AND t.verified_at IS NULL)
    UNION ALL
    SELECT s.trading_book_id,'SESSION',s.id::text,'',s.id,0,'',''
    FROM sessions s JOIN trading_deletion_copy_tasks c ON c.request_id=$1
        AND c.scope_type='SESSION' AND c.scope_id=s.id::text AND c.verified_at IS NULL
    WHERE NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.import_session_id=s.id)
    UNION ALL
    SELECT p.trading_book_id,p.kind,p.scope_id,p.role,p.import_session_id,p.artifact_id,p.artifact_role,COALESCE(p.object_key,'')
    FROM artifact_targets p JOIN trading_deletion_copy_tasks c ON c.request_id=$1 AND c.scope_type=p.kind
        AND c.scope_id=p.scope_id AND c.artifact_role=p.role AND c.verified_at IS NULL
    WHERE ` + deletionworkset.ArtifactWorkspaceUnreferenced + `
      AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.import_session_id=p.import_session_id)
      AND EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1
          AND c.scope_type='SESSION' AND c.scope_id=p.import_session_id::text AND c.artifact_role='' AND c.verified_at IS NOT NULL)
      AND (p.kind='RAW_SLOT' OR EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1
          AND c.scope_type='RAW_SLOT' AND c.scope_id=p.import_session_id::text AND c.artifact_role=p.artifact_role
          AND c.verified_at IS NOT NULL))
    UNION ALL
    SELECT v.trading_book_id,'REVISION',v.id::text,'',0,0,'',''
    FROM revisions v JOIN trading_deletion_revision_tasks t ON t.request_id=$1
        AND t.revision_id=v.id AND t.verified_at IS NULL
)`

const nextInternalCopy = temporaryInventory + internalReadyCopies + `,
next_copy AS (
    SELECT * FROM ready_copies WHERE book_id=$5
    ORDER BY array_position(ARRAY['RUN','SESSION','RAW_SLOT','ARTIFACT','REVISION'],kind),id,role LIMIT 1
)
SELECT i.valid,COALESCE(c.kind,''),COALESCE(c.id,''),COALESCE(c.role,''),COALESCE(c.session_id,0),
       COALESCE(c.artifact_id,0),COALESCE(c.artifact_role,''),COALESCE(c.object_key,'')
FROM inventory_check i LEFT JOIN next_copy c ON TRUE`

const accountTemporaryCopies = temporaryInventory + `,
verified_independent AS (` + independentCheckpointCoverage + `),
unresolved_children AS (` + unresolvedAccountChildren + `),
last_proof AS (
    SELECT max(verified_at) AS at, count(*) FILTER (WHERE verified_at IS NULL)=0 AS all_verified FROM item_proofs
)
SELECT i.valid
       ` + originalAccountBooksMatch + `
       AND (EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1 AND b.independent_request_id IS NOT NULL)
           OR (r.import_session_count=(SELECT count(*) FROM sessions)+` + deletionworkset.DelegatedSessions + `
               AND r.artifact_count=(SELECT count(*) FROM artifacts)+` + deletionworkset.DelegatedArtifacts + `
               AND r.ledger_revision_count=(SELECT count(*) FROM revisions)+` + deletionworkset.DelegatedRevisions + `)),
       p.all_verified AND i.legacy_copies_verified_at IS NOT NULL
       ` + accountCancellationDependenciesClear + `
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u
           WHERE u.trading_book_id IN (SELECT book_id FROM trading_account_deletion_books WHERE request_id=$1)
              OR u.import_session_id IN (SELECT id FROM sessions))
       AND NOT EXISTS (SELECT 1 FROM artifact_targets p WHERE NOT (` + deletionworkset.ArtifactWorkspaceUnreferenced + `)),
       c.verified_at IS NOT NULL,
       (c.verified_at IS NULL OR (isfinite(c.verified_at)
           AND c.verified_at BETWEEN GREATEST(r.requested_at,p.at,i.legacy_copies_verified_at)
               AND LEAST(r.updated_at,statement_timestamp())
           ` + checkpointCoversIndependentBooks + `))
FROM trading_deletion_requests r CROSS JOIN inventory_check i CROSS JOIN last_proof p
LEFT JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component=$5
WHERE r.id=$1`
