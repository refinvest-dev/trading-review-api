-- Candidate of the Auth-owned Member lock for Raw-only DELETE. Auth has not
-- named or defined this function yet; it mirrors the Account DELETE candidate
-- and is test-only. The Go caller depends on the name and on the boolean contract:
-- true = allowed at the approved revision, false = denied, NULL = revision changed.
ALTER TABLE auth_authority_callers ADD COLUMN artifact_delete_allowed boolean NOT NULL DEFAULT false;
UPDATE auth_authority_callers SET artifact_delete_allowed=true WHERE caller_id='core-api';

CREATE FUNCTION lock_trading_source_artifact_delete_member(target_member_id bigint, approved_revision bigint)
RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
RETURN (
    WITH policy AS MATERIALIZED (
        SELECT p.singleton FROM auth_authority_policy p
        WHERE p.singleton=1 AND p.schema_version=1 AND p.ready AND NOT pg_is_in_recovery()
        FOR SHARE OF p
    ), callers AS MATERIALIZED (
        SELECT c.caller_id,c.enabled,c.ingress,c.authority,c.artifact_delete_allowed
        FROM auth_authority_callers c CROSS JOIN policy
        WHERE c.caller_id IN ('core-api','trading-review-api')
        ORDER BY c.caller_id FOR SHARE OF c
    )
    SELECT CASE
        WHEN NOT a.allowed OR NOT c.enabled OR NOT c.ingress OR NOT c.artifact_delete_allowed
          OR NOT q.enabled OR NOT q.authority THEN false
        WHEN a.revision=approved_revision THEN true
        ELSE NULL
    END
    FROM auth_member_access a
    JOIN callers c ON c.caller_id='core-api'
    JOIN callers q ON q.caller_id='trading-review-api'
    WHERE a.member_id=target_member_id AND target_member_id>0 AND approved_revision>0
    FOR SHARE OF a
);
REVOKE ALL ON FUNCTION lock_trading_source_artifact_delete_member(bigint,bigint) FROM PUBLIC;
