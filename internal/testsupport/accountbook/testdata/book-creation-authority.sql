-- Integration fixture for the Auth-owned function that Core must provide before Book rollout.
CREATE TABLE auth_member_access (
    member_id bigint PRIMARY KEY REFERENCES members(id) ON DELETE RESTRICT,
    allowed boolean NOT NULL DEFAULT FALSE,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0)
);
INSERT INTO auth_member_access(member_id, allowed) SELECT id, true FROM members;

CREATE FUNCTION lock_trading_book_create_member(target_member_id bigint, approved_revision bigint)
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

REVOKE ALL ON FUNCTION lock_trading_book_create_member(bigint, bigint) FROM PUBLIC;
