package bookdeletion

// The live Book is still locked and its primary rows are still present. A
// missing row in a captured workset must not look like confirmed absence.
const temporaryCopiesEvidence = `
WITH live_sessions AS (
    SELECT id, trading_book_id FROM trading_import_sessions WHERE owner_member_id=$4 AND trading_book_id=$3
), live_inventory AS (
    SELECT 'SESSION', s.id::text, s.trading_book_id, $2::bigint::text, NULL::text FROM live_sessions s
    UNION ALL
    SELECT 'ARTIFACT', a.id::text, a.import_session_id, a.artifact_role, a.object_key
    FROM trading_source_artifacts a JOIN live_sessions s ON s.id=a.import_session_id
    UNION ALL
    SELECT 'REVISION', r.id::text, r.import_session_id, '', NULL::text
    FROM trading_ledger_revisions r JOIN live_sessions s ON s.id=r.import_session_id AND s.trading_book_id=r.trading_book_id
), captured_inventory(kind, identity, parent_id, detail, locator) AS (
    SELECT 'SESSION', session_id::text, book_id, account_id::text, NULL::text
    FROM trading_deletion_session_tasks WHERE request_id=$1
    UNION ALL
    SELECT 'ARTIFACT', artifact_id::text, session_id, artifact_role, object_key
    FROM trading_deletion_object_tasks WHERE request_id=$1
    UNION ALL
    SELECT 'REVISION', revision_id::text, r.import_session_id, '', NULL::text
    FROM trading_deletion_revision_tasks t LEFT JOIN trading_ledger_revisions r ON r.id=t.revision_id WHERE t.request_id=$1
), live_runs AS (
    SELECT r.id, r.import_session_id, r.attempt_token, r.deletion_generation
    FROM trading_normalization_runs r JOIN live_sessions s ON s.id=r.import_session_id
    WHERE r.trading_book_id=$3 AND r.owner_member_id=$4
), live_attempts AS (
    SELECT id, import_session_id, attempt_token, deletion_generation FROM live_runs
    UNION
    SELECT r.id, r.import_session_id, a.attempt_token, r.deletion_generation
    FROM live_runs r JOIN trading_normalization_attempts a ON a.run_id=r.id
), captured_attempts AS (
    SELECT run_id, session_id, attempt_token, deletion_generation
    FROM trading_deletion_runtime_tasks WHERE request_id=$1
), expected_copies(request_id, scope_type, scope_id, artifact_role) AS (
` + worksetCopyScopes + `
), captured_copies AS (
    SELECT request_id, scope_type, scope_id, artifact_role FROM trading_deletion_copy_tasks WHERE request_id=$1
), item_proofs AS (
    SELECT verified_at FROM trading_deletion_copy_tasks WHERE request_id=$1
    UNION ALL SELECT verified_at FROM trading_deletion_revision_tasks WHERE request_id=$1
    UNION ALL SELECT verified_at FROM trading_deletion_runtime_tasks WHERE request_id=$1
    UNION ALL SELECT legacy_copies_verified_at FROM trading_deletion_worksets WHERE request_id=$1
), proof_summary AS (
    SELECT count(*) FILTER (WHERE verified_at IS NULL)=0 AS all_verified,
           max(verified_at) FILTER (WHERE isfinite(verified_at)) AS latest
    FROM item_proofs
), unresolved_children AS (
    SELECT d.id
    FROM trading_deletion_requests d
    LEFT JOIN trading_source_artifacts a ON d.target_type='TRADING_SOURCE_ARTIFACT' AND a.id=d.target_id
    LEFT JOIN trading_import_sessions s ON s.owner_member_id=d.owner_member_id
        AND s.id=CASE WHEN d.target_type='TRADING_IMPORT_SESSION' THEN d.target_id ELSE a.import_session_id END
    WHERE d.owner_member_id=$4 AND d.target_type IN ('TRADING_IMPORT_SESSION','TRADING_SOURCE_ARTIFACT')
      AND (s.trading_book_id=$3
           OR EXISTS (SELECT 1 FROM trading_deletion_session_tasks t WHERE t.request_id=d.id AND t.book_id=$3)
           OR (s.id IS NULL AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks t WHERE t.request_id=d.id)))
      AND (d.state<>'COMPLETED' OR d.completed_at IS NULL OR NOT isfinite(d.completed_at)
           OR d.completed_at<d.requested_at OR d.completed_at>d.updated_at OR d.legacy_coverage_unknown
           OR (SELECT count(*) FROM trading_deletion_checkpoints c
               WHERE c.request_id=d.id AND c.verified_at BETWEEN d.requested_at AND d.completed_at
                 AND (c.component IN ('RAW_OBJECTS','RAW_KEYS','TEMPORARY_COPIES','COMPUTE_RUNTIME')
                      OR (d.target_type='TRADING_IMPORT_SESSION' AND c.component IN ('PRIMARY_DATA','DERIVED_RESULTS'))))
              <> CASE WHEN d.target_type='TRADING_SOURCE_ARTIFACT' THEN 4 ELSE 6 END)
)
SELECT isfinite(w.captured_at) AND w.captured_at=r.requested_at
       AND r.import_session_count=(SELECT count(*) FROM captured_inventory WHERE kind='SESSION')
       AND r.artifact_count=(SELECT count(*) FROM captured_inventory WHERE kind='ARTIFACT')
       AND r.ledger_revision_count=(SELECT count(*) FROM captured_inventory WHERE kind='REVISION')
       AND NOT EXISTS (SELECT * FROM live_inventory EXCEPT ALL SELECT * FROM captured_inventory)
       AND NOT EXISTS (SELECT * FROM captured_inventory EXCEPT ALL SELECT * FROM live_inventory)
       AND NOT EXISTS (SELECT 1 FROM captured_inventory
           WHERE (kind='ARTIFACT' AND (detail IS NULL OR detail NOT IN ('TRADE_HISTORY','POSITION_HISTORY')))
              OR (kind='REVISION' AND identity='00000000-0000-0000-0000-000000000000'))
       AND NOT EXISTS (SELECT * FROM live_attempts EXCEPT SELECT * FROM captured_attempts)
       AND NOT EXISTS (SELECT * FROM captured_attempts EXCEPT SELECT * FROM live_attempts)
       AND NOT EXISTS (SELECT * FROM expected_copies EXCEPT SELECT * FROM captured_copies)
       AND NOT EXISTS (SELECT * FROM captured_copies EXCEPT SELECT * FROM expected_copies)
       AND NOT EXISTS (SELECT 1 FROM item_proofs p WHERE p.verified_at IS NOT NULL
           AND (NOT isfinite(p.verified_at) OR p.verified_at<w.captured_at OR p.verified_at>r.updated_at))
       AND (c.verified_at IS NULL OR (isfinite(c.verified_at) AND c.verified_at<=r.updated_at)),
       proofs.all_verified AND r.analysis_run_count=0 AND r.reprocessing_run_count=0
       AND NOT EXISTS (SELECT 1 FROM unresolved_children)
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.trading_book_id=$3
           OR u.import_session_id IN (SELECT id FROM live_sessions)),
       GREATEST(CASE WHEN isfinite(w.captured_at) THEN w.captured_at ELSE statement_timestamp() END, proofs.latest),
       CASE WHEN isfinite(c.verified_at) THEN c.verified_at END
FROM trading_deletion_requests r
JOIN trading_deletion_worksets w ON w.request_id=r.id
LEFT JOIN trading_deletion_checkpoints c ON c.request_id=r.id AND c.component='TEMPORARY_COPIES'
CROSS JOIN proof_summary proofs
WHERE r.id=$1`
