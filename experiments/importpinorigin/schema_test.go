package importpinorigin_test

// This is disposable experimental DDL, not a production migration/profile.
const fixtureDDL = `
CREATE TABLE ip_accounts (
    id bigint PRIMARY KEY,
    owner_id bigint NOT NULL,
    blocked boolean NOT NULL DEFAULT false,
    UNIQUE (id, owner_id)
);
CREATE TABLE ip_books (
    id bigint PRIMARY KEY,
    owner_id bigint NOT NULL,
    account_id bigint NOT NULL,
    blocked boolean NOT NULL DEFAULT false,
    UNIQUE (id, owner_id),
    FOREIGN KEY (account_id, owner_id)
        REFERENCES ip_accounts(id, owner_id) ON DELETE RESTRICT
);
INSERT INTO ip_accounts(id, owner_id) VALUES (1, 7), (2, 8);
INSERT INTO ip_books(id, owner_id, account_id) VALUES (10, 7, 1), (20, 8, 2);

CREATE TABLE ip_artifacts (
    content_sha256 text PRIMARY KEY CHECK (content_sha256 ~ '^[0-9a-f]{64}$'),
    content_bytes bytea NOT NULL,
    byte_count bigint NOT NULL,
    txid bigint NOT NULL DEFAULT txid_current(),
    CONSTRAINT ip_artifact_size CHECK (
        byte_count = octet_length(content_bytes) AND byte_count BETWEEN 1 AND 262144
    ),
    CONSTRAINT ip_artifact_digest CHECK (
        content_sha256 = encode(sha256(content_bytes), 'hex')
    )
);
CREATE TABLE ip_sessions (
    id bigint PRIMARY KEY CHECK (id > 0),
    owner_id bigint NOT NULL,
    book_id bigint NOT NULL,
    native_origin_id bigint,
    policy_json text NOT NULL,
    pin_json text NOT NULL,
    raw_removed boolean NOT NULL DEFAULT false,
    txid bigint NOT NULL DEFAULT txid_current(),
    UNIQUE (id, owner_id),
    CHECK (native_origin_id IS NULL OR native_origin_id = id),
    FOREIGN KEY (book_id, owner_id)
        REFERENCES ip_books(id, owner_id) ON DELETE RESTRICT
);
CREATE TABLE ip_origins (
    session_id bigint PRIMARY KEY,
    owner_id bigint NOT NULL,
    hash_rule text NOT NULL CHECK (hash_rule = 'TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1'),
    manifest_sha256 text NOT NULL REFERENCES ip_artifacts(content_sha256) ON DELETE RESTRICT,
    profile_id text NOT NULL CHECK (length(profile_id) > 0),
    evidence_sha256 text NOT NULL REFERENCES ip_artifacts(content_sha256) ON DELETE RESTRICT,
    terms_id text NOT NULL CHECK (length(terms_id) > 0),
    terms_sha256 text NOT NULL REFERENCES ip_artifacts(content_sha256) ON DELETE RESTRICT,
    txid bigint NOT NULL DEFAULT txid_current(),
    UNIQUE (session_id, owner_id),
    FOREIGN KEY (session_id, owner_id)
        REFERENCES ip_sessions(id, owner_id) ON DELETE RESTRICT
);
ALTER TABLE ip_sessions ADD CONSTRAINT ip_session_native_origin
    FOREIGN KEY (native_origin_id, owner_id) REFERENCES ip_origins(session_id, owner_id)
    ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE ip_requests (
    owner_id bigint NOT NULL,
    request_key text NOT NULL,
    fingerprint text NOT NULL,
    resource_id bigint,
    txid bigint NOT NULL DEFAULT txid_current(),
    PRIMARY KEY (owner_id, request_key),
    FOREIGN KEY (resource_id, owner_id)
        REFERENCES ip_sessions(id, owner_id) ON DELETE RESTRICT
);

CREATE FUNCTION ip_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW IS DISTINCT FROM OLD THEN
        RAISE EXCEPTION 'immutable fixture row' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER ip_artifact_immutable BEFORE UPDATE ON ip_artifacts
    FOR EACH ROW EXECUTE FUNCTION ip_immutable();
CREATE TRIGGER ip_origin_immutable BEFORE UPDATE ON ip_origins
    FOR EACH ROW EXECUTE FUNCTION ip_immutable();

CREATE FUNCTION ip_session_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.id, NEW.owner_id, NEW.book_id, NEW.native_origin_id, NEW.policy_json, NEW.pin_json)
        IS DISTINCT FROM
       (OLD.id, OLD.owner_id, OLD.book_id, OLD.native_origin_id, OLD.policy_json, OLD.pin_json) THEN
        RAISE EXCEPTION 'immutable session identity' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER ip_session_immutable BEFORE UPDATE ON ip_sessions
    FOR EACH ROW EXECUTE FUNCTION ip_session_immutable();

CREATE FUNCTION ip_request_bind_once() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.owner_id, NEW.request_key, NEW.fingerprint)
        IS DISTINCT FROM (OLD.owner_id, OLD.request_key, OLD.fingerprint)
        OR (OLD.resource_id IS NOT NULL AND NEW.resource_id IS DISTINCT FROM OLD.resource_id) THEN
        RAISE EXCEPTION 'immutable request binding' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER ip_request_bind_once BEFORE UPDATE ON ip_requests
    FOR EACH ROW EXECUTE FUNCTION ip_request_bind_once();
`
