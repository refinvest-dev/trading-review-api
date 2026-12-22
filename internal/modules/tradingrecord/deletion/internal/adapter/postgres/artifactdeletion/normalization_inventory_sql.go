package artifactdeletion

// Fingerprint captured identities, excluding receipt timestamps and mutable
// progress. An empty set is valid only when it equals the admission snapshot.
const normalizationInventoryHash = `
sha256(convert_to(jsonb_build_array(
    r.id, r.owner_member_id, r.target_id, r.deletion_generation,
    r.legacy_coverage_unknown, d.unresolved_run_ids,
    (SELECT jsonb_agg(jsonb_build_array(s.account_id,s.book_id,s.session_id) ORDER BY s.session_id)
        FROM trading_deletion_session_tasks s WHERE s.request_id=r.id),
    (SELECT jsonb_agg(jsonb_build_array(o.artifact_id,o.session_id,o.artifact_role) ORDER BY o.artifact_id)
        FROM trading_deletion_object_tasks o WHERE o.request_id=r.id),
    (SELECT jsonb_agg(jsonb_build_array(t.run_id,t.attempt_token,t.session_id,t.deletion_generation,t.current_deletion_generation)
        ORDER BY t.run_id,t.attempt_token)
        FROM trading_deletion_runtime_tasks t WHERE t.request_id=r.id),
    (SELECT jsonb_agg(jsonb_build_array(t.dispatch_id,t.run_id) ORDER BY t.dispatch_id)
        FROM trading_deletion_dispatch_tasks t WHERE t.request_id=r.id)
)::text,'UTF8'))`

const sealNormalizationInventory = `
UPDATE trading_raw_artifact_deletion_details d SET normalization_inventory_hash=` + normalizationInventoryHash + `
FROM trading_deletion_requests r
WHERE r.id=$1 AND d.request_id=r.id AND d.normalization_inventory_hash IS NULL
    AND ARRAY(SELECT DISTINCT t.run_id::text FROM trading_deletion_runtime_tasks t
        WHERE t.request_id=r.id ORDER BY t.run_id::text)=$2::text[]`
