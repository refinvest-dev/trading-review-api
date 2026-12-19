package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

// Detect a missing or changed capture in either direction before selecting a
// Run. A misplaced task is also found by live Run identity where possible.
const internalNormalization = `
WITH live_sessions AS (
    SELECT id,owner_member_id FROM trading_import_sessions WHERE trading_book_id=$3
        AND id NOT IN ` + deletionworkset.DelegatedSessionIDs + `
), captured_sessions AS (
    SELECT session_id,account_id FROM trading_deletion_session_tasks WHERE request_id=$1 AND book_id=$3
), live_runs AS (
    SELECT n.id,n.import_session_id,n.attempt_token,n.deletion_generation,
           n.owner_member_id=$4 AND n.trading_book_id=$3
               AND EXISTS (SELECT 1 FROM live_sessions s WHERE s.id=n.import_session_id) AS owned
    FROM trading_normalization_runs n
    WHERE (n.trading_book_id=$3 OR n.import_session_id IN (SELECT id FROM live_sessions))
        AND n.import_session_id NOT IN ` + deletionworkset.DelegatedSessionIDs + `
), live_attempts AS (
    SELECT id,import_session_id,attempt_token,deletion_generation FROM live_runs
    UNION
    SELECT n.id,n.import_session_id,a.attempt_token,n.deletion_generation
    FROM trading_normalization_attempts a JOIN live_runs n ON n.id=a.run_id
), captured_attempts AS (
    SELECT t.run_id,t.session_id,t.attempt_token,t.deletion_generation,t.current_deletion_generation,t.verified_at
    FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1 AND
        (t.session_id IN (SELECT session_id FROM captured_sessions)
         OR t.run_id IN (SELECT id FROM live_runs))
), captured_identities AS (
    SELECT run_id,session_id,attempt_token,deletion_generation FROM captured_attempts
), live_dispatches AS (
    SELECT id,run_id,compute_key FROM trading_normalization_dispatches WHERE run_id IN (SELECT id FROM live_runs)
), captured_dispatches AS (
    SELECT dispatch_id,run_id,compute_key FROM trading_deletion_dispatch_tasks
    WHERE request_id=$1 AND (run_id IN (SELECT id FROM live_runs)
        OR run_id IN (SELECT run_id FROM captured_attempts))
), pending AS (
    SELECT n.id,n.import_session_id,n.deletion_generation FROM live_runs n
    WHERE EXISTS (SELECT 1 FROM captured_attempts a WHERE a.run_id=n.id AND a.verified_at IS NULL)
    ORDER BY n.id LIMIT 1
)
SELECT NOT EXISTS (SELECT 1 FROM live_sessions WHERE owner_member_id<>$4 OR id<=0)
   AND NOT EXISTS (SELECT id FROM live_sessions EXCEPT SELECT session_id FROM captured_sessions)
   AND NOT EXISTS (SELECT session_id FROM captured_sessions EXCEPT SELECT id FROM live_sessions)
   AND NOT EXISTS (SELECT 1 FROM captured_sessions WHERE account_id IS DISTINCT FROM $2)
   AND NOT EXISTS (SELECT 1 FROM live_runs WHERE owned IS NOT TRUE OR deletion_generation<0
       OR id='00000000-0000-0000-0000-000000000000')
   AND NOT EXISTS (SELECT * FROM live_attempts EXCEPT SELECT * FROM captured_identities)
   AND NOT EXISTS (SELECT * FROM captured_identities EXCEPT SELECT * FROM live_attempts)
   AND NOT EXISTS (SELECT * FROM live_dispatches EXCEPT SELECT * FROM captured_dispatches)
   AND NOT EXISTS (SELECT * FROM captured_dispatches EXCEPT SELECT * FROM live_dispatches)
   AND NOT EXISTS (SELECT 1 FROM captured_attempts a WHERE a.current_deletion_generation IS DISTINCT FROM $5
       OR a.attempt_token='00000000-0000-0000-0000-000000000000'
       OR (a.verified_at IS NOT NULL
           AND (NOT isfinite(a.verified_at) OR a.verified_at<r.requested_at OR a.verified_at>r.updated_at)))
   AND NOT EXISTS (SELECT 1 FROM captured_attempts GROUP BY run_id
       HAVING count(DISTINCT verified_at)>1
           OR (count(verified_at)>0 AND count(verified_at)<count(*))),
   COALESCE(p.id::text,''),COALESCE(p.import_session_id,0),COALESCE(p.deletion_generation,0)
FROM trading_deletion_requests r LEFT JOIN pending p ON TRUE WHERE r.id=$1`
