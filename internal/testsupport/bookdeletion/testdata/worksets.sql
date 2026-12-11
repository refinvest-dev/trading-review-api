-- Core-compatible projection of the V1/V2/V3/V5/V13/V14/V17 tables used during admission.
ALTER TABLE trading_deleted_resources ADD FOREIGN KEY (deletion_request_id) REFERENCES trading_deletion_requests(id);
CREATE UNIQUE INDEX trading_deletion_original_scope_uq ON trading_deletion_requests(owner_member_id,target_type,target_id);

CREATE TABLE trading_normalization_runs (
    id uuid PRIMARY KEY, import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    trading_book_id bigint NOT NULL REFERENCES trading_books(id), owner_member_id bigint NOT NULL,
    attempt_token uuid NOT NULL, compute_job_id varchar(160), deletion_generation bigint NOT NULL
);
CREATE TABLE trading_normalization_attempts (
    run_id uuid NOT NULL REFERENCES trading_normalization_runs(id), attempt_token uuid PRIMARY KEY, compute_job_id varchar(160)
);
CREATE TABLE trading_normalization_dispatches (
    id uuid PRIMARY KEY, run_id uuid NOT NULL REFERENCES trading_normalization_runs(id), compute_key char(64) NOT NULL
);

CREATE TABLE trading_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id), captured_at timestamptz NOT NULL,
    legacy_copies_verified_at timestamptz
);
CREATE TABLE trading_deletion_session_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), session_id bigint NOT NULL,
    book_id bigint NOT NULL, account_id bigint NOT NULL, PRIMARY KEY (request_id,session_id)
);
CREATE TABLE trading_deletion_object_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), artifact_id bigint NOT NULL,
    object_key text, session_id bigint, artifact_role text, verified_at timestamptz, PRIMARY KEY (request_id,artifact_id)
);
CREATE TABLE trading_deletion_revision_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), revision_id uuid NOT NULL,
    verified_at timestamptz, PRIMARY KEY (request_id,revision_id)
);
CREATE TABLE trading_deletion_runtime_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), run_id uuid NOT NULL, attempt_token uuid NOT NULL,
    compute_job_id varchar(160), deletion_generation bigint NOT NULL, current_deletion_generation bigint NOT NULL,
    session_id bigint, verified_at timestamptz, PRIMARY KEY (request_id,run_id,attempt_token)
);
CREATE TABLE trading_deletion_dispatch_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), dispatch_id uuid NOT NULL, run_id uuid NOT NULL,
    compute_key char(64) NOT NULL, PRIMARY KEY (request_id,dispatch_id)
);
CREATE TABLE trading_deletion_copy_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), scope_type text NOT NULL, scope_id text NOT NULL,
    artifact_role text NOT NULL DEFAULT '', verified_at timestamptz, PRIMARY KEY (request_id,scope_type,scope_id,artifact_role)
);

-- Test-only participants exercise the shared transaction and foreign keys to Record.
CREATE TABLE fixture_related_runs (
    kind text NOT NULL, id bigint NOT NULL, owner_id bigint NOT NULL, book_id bigint NOT NULL, PRIMARY KEY (kind,id)
);
CREATE TABLE fixture_cleanup_intents (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), kind text NOT NULL,
    run_id bigint NOT NULL, generation bigint NOT NULL, PRIMARY KEY (request_id,kind,run_id),
    FOREIGN KEY (kind,run_id) REFERENCES fixture_related_runs(kind,id)
);
