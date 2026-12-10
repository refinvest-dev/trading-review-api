CREATE TABLE trading_deletion_requests (
    id bigint PRIMARY KEY, owner_member_id bigint NOT NULL REFERENCES members(id),
    target_type text NOT NULL, target_id bigint NOT NULL, requested_scope text NOT NULL,
    deletion_generation bigint NOT NULL, state text NOT NULL,
    account_count bigint NOT NULL, book_count bigint NOT NULL, import_session_count bigint NOT NULL, artifact_count bigint NOT NULL,
    ledger_revision_count bigint NOT NULL, analysis_run_count bigint NOT NULL, reprocessing_run_count bigint NOT NULL,
    count_snapshot_status text NOT NULL DEFAULT 'LEGACY_PARTIAL',
    revoked_at timestamptz NOT NULL, requested_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    backup_purge_due_at timestamptz NOT NULL, completed_at timestamptz, failure_code text,
    attempt_count int NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    execution_lease_token uuid, execution_lease_expires_at timestamptz,
    next_attempt_at timestamptz NOT NULL DEFAULT '-infinity',
    execution_policy_version text NOT NULL DEFAULT 'DELETION_EXECUTION_V1',
    legacy_coverage_unknown boolean NOT NULL DEFAULT false,
    remediation_of bigint REFERENCES trading_deletion_requests(id),
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0)
);
CREATE TABLE trading_deletion_checkpoints (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    component text NOT NULL, verified_at timestamptz NOT NULL, PRIMARY KEY (request_id, component)
);
