-- Go-owned local upload journal. Apply explicitly after the Trading Review baseline.
CREATE TABLE trading_raw_upload_candidates (
    storage_id uuid NOT NULL,
    object_key varchar(160) PRIMARY KEY,
    artifact_id bigint NOT NULL UNIQUE CHECK (artifact_id > 0),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    trading_book_id bigint NOT NULL CHECK (trading_book_id > 0),
    import_session_id bigint NOT NULL CHECK (import_session_id > 0),
    session_generation bigint NOT NULL CHECK (session_generation >= 0),
    expires_at timestamptz NOT NULL,
    discard boolean NOT NULL DEFAULT false
);
CREATE INDEX trading_raw_upload_candidates_due_idx
    ON trading_raw_upload_candidates (storage_id, expires_at, object_key);
