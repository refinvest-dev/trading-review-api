-- Auth-owned candidate. Install in one transaction with a trusted search_path
-- that resolves auth_member_access in the current schema. The Auth installer
-- owns the function and has only the table privileges required for its lock.
-- Separately GRANT EXECUTE to the named Go runtime role in that same transaction.
CREATE FUNCTION lock_trading_account_create_member(target_member_id bigint, approved_revision bigint)
RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
RETURN (
    SELECT CASE
        WHEN NOT access.allowed THEN FALSE
        WHEN access.revision = approved_revision THEN TRUE
        ELSE NULL
    END
    FROM auth_member_access AS access
    WHERE access.member_id = target_member_id
      AND target_member_id > 0
      AND approved_revision > 0
    FOR SHARE OF access
);

REVOKE ALL ON FUNCTION lock_trading_account_create_member(bigint, bigint) FROM PUBLIC;
