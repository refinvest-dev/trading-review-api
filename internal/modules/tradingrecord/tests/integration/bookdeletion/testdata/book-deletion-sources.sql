CREATE TABLE trading_import_sessions (
    id bigint PRIMARY KEY, trading_book_id bigint NOT NULL REFERENCES trading_books(id),
    owner_member_id bigint NOT NULL, deletion_generation bigint NOT NULL
);
CREATE TABLE trading_source_artifacts (
    id bigint PRIMARY KEY, import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    object_key text, artifact_role text NOT NULL, retention_status text NOT NULL DEFAULT 'ACTIVE',
    wrapped_dek bytea, key_version text, filename text, deleted_at timestamptz, deletion_failure text
);
CREATE TABLE trading_ledger_revisions (
    id uuid PRIMARY KEY, trading_book_id bigint NOT NULL REFERENCES trading_books(id),
    import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    UNIQUE (id, trading_book_id)
);
