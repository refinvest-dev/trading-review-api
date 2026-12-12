-- Run after 0002 and the Record/Reprocessing inventory schema with deletion writers paused.
-- Recover only Go originals with corroborating provenance. A purged Book with
-- no Sessions has no trustworthy historical parent and remains unbound.
INSERT INTO trading_book_deletion_parents (request_id,owner_member_id,account_id,book_id,deletion_generation)
SELECT r.id,r.owner_member_id,COALESCE(b.account_id,s.parent_id),r.target_id,r.deletion_generation
FROM trading_deletion_requests r
JOIN trading_deletion_worksets w ON w.request_id=r.id AND w.captured_at=r.requested_at
JOIN trading_reprocessing_book_deletion_worksets g ON g.request_id=r.id
    AND g.owner_member_id=r.owner_member_id AND g.trading_book_id=r.target_id
    AND g.deletion_generation=r.deletion_generation AND g.run_count=r.reprocessing_run_count
JOIN trading_deleted_resources t ON t.owner_member_id=r.owner_member_id
    AND t.target_type=r.target_type AND t.target_id=r.target_id AND t.deletion_request_id=r.id
LEFT JOIN trading_books b ON b.id=r.target_id
CROSS JOIN LATERAL (
    SELECT count(*) AS task_count, min(account_id) AS parent_id, max(account_id) AS last_parent_id,
           bool_and(book_id=r.target_id AND account_id>0 AND session_id>0) AS valid
    FROM trading_deletion_session_tasks WHERE request_id=r.id
) s
WHERE r.target_type='TRADING_BOOK' AND r.requested_scope='BOOK_SUBTREE'
    AND r.execution_policy_version='DELETION_EXECUTION_V1'
    AND r.count_snapshot_status='REQUEST_TIME_SNAPSHOT' AND NOT r.legacy_coverage_unknown
    AND r.remediation_of IS NULL AND r.deletion_generation>0 AND r.account_count=0 AND r.book_count=1
    AND isfinite(r.requested_at) AND isfinite(r.updated_at) AND r.updated_at>=r.requested_at
    AND s.task_count=r.import_session_count
    AND (s.task_count=0 OR (s.valid AND s.parent_id=s.last_parent_id))
    AND (
        (b.id IS NOT NULL AND b.owner_member_id=r.owner_member_id AND b.account_id>0
            AND b.status='DELETION_PENDING' AND b.deletion_generation=r.deletion_generation
            AND (s.task_count=0 OR s.parent_id=b.account_id))
        OR
        (b.id IS NULL AND s.task_count>0 AND EXISTS (
            SELECT 1 FROM trading_deletion_checkpoints c
            WHERE c.request_id=r.id AND c.component='PRIMARY_DATA' AND isfinite(c.verified_at)
                AND c.verified_at BETWEEN r.requested_at AND r.updated_at))
    )
ON CONFLICT (request_id) DO NOTHING;
