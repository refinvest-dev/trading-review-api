-- The Core Auth candidate member-authority-import-session-delete-candidate.sql (core-api#211), installed on
-- the fixture authority tables. It is test-only here; Auth owns and installs the real function.
ALTER TABLE auth_authority_callers ADD COLUMN import_session_delete_allowed boolean NOT NULL DEFAULT false;
UPDATE auth_authority_callers SET import_session_delete_allowed=true WHERE caller_id='core-api';

CREATE FUNCTION lock_trading_import_session_delete_member(target_member_id bigint, approved_revision bigint)
RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
RETURN (
    WITH policy AS MATERIALIZED (
        SELECT p.singleton
          FROM auth_authority_policy AS p
         WHERE p.singleton = 1 AND p.schema_version = 1 AND p.ready
           AND NOT pg_is_in_recovery()
           AND target_member_id > 0 AND approved_revision > 0
         FOR SHARE OF p
    ), callers AS MATERIALIZED (
        SELECT c.caller_id, c.enabled, c.ingress, c.authority, c.import_session_delete_allowed
          FROM auth_authority_callers AS c CROSS JOIN policy
         WHERE c.caller_id IN ('core-api', 'trading-review-api')
         ORDER BY c.caller_id
         FOR SHARE OF c
    )
    SELECT CASE
        WHEN NOT a.allowed OR NOT c.enabled OR NOT c.ingress OR NOT c.import_session_delete_allowed
          OR NOT q.enabled OR NOT q.authority THEN FALSE
        WHEN a.revision = approved_revision THEN TRUE
        ELSE NULL
    END
      FROM auth_member_access AS a
      JOIN callers AS c ON c.caller_id = 'core-api'
      JOIN callers AS q ON q.caller_id = 'trading-review-api'
     WHERE a.member_id = target_member_id
     FOR SHARE OF a
);

REVOKE ALL ON FUNCTION lock_trading_import_session_delete_member(bigint, bigint) FROM PUBLIC;
