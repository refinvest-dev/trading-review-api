-- The approved pins that an ImportSession was created with (ADR-085, ADR-0003). Import creation and validation need
-- it. Apply after the Core baseline of trading_import_sessions. No environment applies it yet.

-- The exact bytes of a manifest, an approval evidence or a terms snapshot, stored once under their SHA-256.
CREATE TABLE trading_import_pin_artifacts (
    content_sha256 text PRIMARY KEY CHECK (content_sha256 ~ '^[0-9a-f]{64}$'),
    content_bytes bytea NOT NULL,
    byte_count bigint NOT NULL,
    CONSTRAINT trading_import_pin_artifacts_size
        CHECK (byte_count = octet_length(content_bytes) AND byte_count BETWEEN 1 AND 262144),
    CONSTRAINT trading_import_pin_artifacts_digest
        CHECK (content_sha256 = encode(sha256(content_bytes), 'hex'))
);

CREATE TABLE trading_import_pin_origins (
    session_id bigint PRIMARY KEY,
    owner_member_id bigint NOT NULL,
    hash_rule_id text NOT NULL CHECK (hash_rule_id = 'TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1'),
    manifest_sha256 text NOT NULL REFERENCES trading_import_pin_artifacts(content_sha256) ON DELETE RESTRICT,
    profile_id varchar(100) NOT NULL,
    approval_evidence_sha256 text NOT NULL REFERENCES trading_import_pin_artifacts(content_sha256) ON DELETE RESTRICT,
    terms_snapshot_id varchar(100) NOT NULL,
    terms_sha256 text NOT NULL REFERENCES trading_import_pin_artifacts(content_sha256) ON DELETE RESTRICT,
    UNIQUE (session_id, owner_member_id),
    FOREIGN KEY (session_id, owner_member_id)
        REFERENCES trading_import_sessions(id, owner_member_id) ON DELETE RESTRICT
);

-- A Session that Go creates names its own origin. The Sessions that Core created keep NULL, which does not approve
-- their pins. The reference is checked at commit, because the Session is written before its origin.
ALTER TABLE trading_import_sessions
    ADD COLUMN native_pin_origin_id bigint
        CONSTRAINT trading_import_sessions_native_pin_origin_self CHECK (native_pin_origin_id = id);
ALTER TABLE trading_import_sessions
    ADD CONSTRAINT trading_import_sessions_native_pin_origin_fk
        FOREIGN KEY (native_pin_origin_id, owner_member_id)
        REFERENCES trading_import_pin_origins(session_id, owner_member_id)
        ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED;

-- A deletion removes the origins of its Sessions, and each removal looks for a Session that still names the origin.
CREATE INDEX trading_import_sessions_native_pin_origin_idx
    ON trading_import_sessions (native_pin_origin_id) WHERE native_pin_origin_id IS NOT NULL;

CREATE FUNCTION reject_trading_import_pin_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path TO pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW IS DISTINCT FROM OLD THEN
        RAISE EXCEPTION 'Import pin records are immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trading_import_pin_artifacts_immutable
    BEFORE UPDATE ON trading_import_pin_artifacts
    FOR EACH ROW EXECUTE FUNCTION reject_trading_import_pin_change();
CREATE TRIGGER trading_import_pin_origins_immutable
    BEFORE UPDATE ON trading_import_pin_origins
    FOR EACH ROW EXECUTE FUNCTION reject_trading_import_pin_change();
