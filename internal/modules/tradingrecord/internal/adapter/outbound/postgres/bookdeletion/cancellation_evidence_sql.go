package bookdeletion

// Shared inventory queries use request, Account, Book, and owner IDs in that order.

const bookLiveSessions = `live_sessions AS (
    SELECT id, trading_book_id FROM trading_import_sessions WHERE owner_member_id=$4 AND trading_book_id=$3
)`

const bookNormalizationAttempts = `live_runs AS (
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
)`

const unresolvedBookChildren = `unresolved_children AS (
    SELECT d.id
    FROM trading_deletion_requests d
    JOIN trading_deletion_requests root ON root.id=$1 AND d.owner_member_id=root.owner_member_id
    LEFT JOIN trading_source_artifacts a ON d.target_type='TRADING_SOURCE_ARTIFACT' AND a.id=d.target_id
    LEFT JOIN trading_import_sessions s ON s.owner_member_id=d.owner_member_id
        AND s.id=CASE WHEN d.target_type='TRADING_IMPORT_SESSION' THEN d.target_id ELSE a.import_session_id END
    WHERE d.target_type IN ('TRADING_IMPORT_SESSION','TRADING_SOURCE_ARTIFACT')
      AND (s.trading_book_id=root.target_id
           OR EXISTS (SELECT 1 FROM trading_deletion_session_tasks t WHERE t.request_id=d.id AND t.book_id=root.target_id)
           OR (s.id IS NULL AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks t WHERE t.request_id=d.id)))
      AND (d.state<>'COMPLETED' OR d.completed_at IS NULL OR NOT isfinite(d.completed_at)
           OR d.completed_at<d.requested_at OR d.completed_at>d.updated_at OR d.legacy_coverage_unknown
           OR (SELECT count(*) FROM trading_deletion_checkpoints c
               WHERE c.request_id=d.id AND c.verified_at BETWEEN d.requested_at AND d.completed_at
                 AND (c.component IN ('RAW_OBJECTS','RAW_KEYS','TEMPORARY_COPIES','COMPUTE_RUNTIME')
                      OR (d.target_type='TRADING_IMPORT_SESSION' AND c.component IN ('PRIMARY_DATA','DERIVED_RESULTS'))))
              <> CASE WHEN d.target_type='TRADING_SOURCE_ARTIFACT' THEN 4 ELSE 6 END)
)`
