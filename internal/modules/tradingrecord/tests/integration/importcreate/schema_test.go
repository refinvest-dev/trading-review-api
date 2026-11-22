package importcreate_test

// Owned disposable schema only. This is not an install/upgrade migration.
// txid columns are observation aids, not production fields or security proofs.
const importSchema = `
CREATE TABLE trading_idempotency (
    owner_member_id bigint NOT NULL REFERENCES members(id),
    operation_id varchar(80) NOT NULL,
    request_key varchar(128) NOT NULL,
    payload_fingerprint char(64) NOT NULL,
    resource_id bigint,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    txid bigint NOT NULL DEFAULT txid_current(),
    PRIMARY KEY (owner_member_id,operation_id,request_key)
);
CREATE TABLE trading_import_sessions (
    id bigint PRIMARY KEY,
    trading_book_id bigint NOT NULL,
    owner_member_id bigint NOT NULL,
    source_timezone varchar(100) NOT NULL,
    review_timezone varchar(100) NOT NULL,
    declared_position_mode varchar(20) NOT NULL CHECK (declared_position_mode='ONE_WAY'),
    data_policy_version varchar(100) NOT NULL,
    retention_policy varchar(100) NOT NULL,
    masking_policy_version varchar(100) NOT NULL,
    evidence_retention varchar(30) NOT NULL CHECK (evidence_retention='BOOK_LIFECYCLE'),
    deletion_policy_version varchar(100) NOT NULL,
    version_set_json text NOT NULL,
    status varchar(20) NOT NULL CHECK (
        status IN ('RECEIVED','VALIDATING','ACCEPTED','REJECTED','PROCESSING_FAILED')
    ),
    deletion_generation bigint NOT NULL DEFAULT 0 CHECK (deletion_generation>=0),
    deletion_pending boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    version bigint NOT NULL DEFAULT 0 CHECK (version>=0),
    native_pin_origin_id bigint CHECK (native_pin_origin_id IS NULL OR native_pin_origin_id=id),
    txid bigint NOT NULL DEFAULT txid_current(),
    CONSTRAINT import_book_fk FOREIGN KEY (trading_book_id,owner_member_id)
        REFERENCES trading_books(id,owner_member_id),
    UNIQUE (id,owner_member_id)
);
CREATE TABLE trading_import_pin_artifacts (
    content_sha256 text PRIMARY KEY CHECK (content_sha256 ~ '^[0-9a-f]{64}$'),
    content_bytes bytea NOT NULL,
    byte_count bigint NOT NULL,
    txid bigint NOT NULL DEFAULT txid_current(),
    CONSTRAINT pin_artifact_size CHECK (
        byte_count=octet_length(content_bytes) AND byte_count BETWEEN 1 AND 262144
    ),
    CONSTRAINT pin_artifact_digest CHECK (content_sha256=encode(sha256(content_bytes),'hex'))
);
CREATE TABLE trading_import_pin_origins (
    session_id bigint PRIMARY KEY,
    owner_member_id bigint NOT NULL,
    hash_rule_id text NOT NULL CHECK (hash_rule_id='TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1'),
    manifest_sha256 text NOT NULL REFERENCES trading_import_pin_artifacts(content_sha256) ON DELETE RESTRICT,
    profile_id varchar(100) NOT NULL,
    approval_evidence_sha256 text NOT NULL REFERENCES trading_import_pin_artifacts(content_sha256) ON DELETE RESTRICT,
    terms_snapshot_id varchar(100) NOT NULL,
    terms_sha256 text NOT NULL REFERENCES trading_import_pin_artifacts(content_sha256) ON DELETE RESTRICT,
    txid bigint NOT NULL DEFAULT txid_current(),
    UNIQUE (session_id,owner_member_id),
    FOREIGN KEY (session_id,owner_member_id) REFERENCES trading_import_sessions(id,owner_member_id) ON DELETE RESTRICT
);
ALTER TABLE trading_import_sessions ADD CONSTRAINT native_pin_origin_fk
    FOREIGN KEY (native_pin_origin_id,owner_member_id)
    REFERENCES trading_import_pin_origins(session_id,owner_member_id)
    ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED;

CREATE FUNCTION pin_metadata_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW IS DISTINCT FROM OLD THEN
        RAISE EXCEPTION 'immutable pin metadata' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER pin_artifact_immutable BEFORE UPDATE ON trading_import_pin_artifacts
    FOR EACH ROW EXECUTE FUNCTION pin_metadata_immutable();
CREATE TRIGGER pin_origin_immutable BEFORE UPDATE ON trading_import_pin_origins
    FOR EACH ROW EXECUTE FUNCTION pin_metadata_immutable();
`
