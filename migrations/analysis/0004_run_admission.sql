-- ADR-102 admission: a Run, its Dispatch and the request keys bound to it, all
-- written in one transaction. Result columns arrive with the publication unit and
-- the Dispatch lease columns with the Worker.
CREATE TABLE trading_analysis_runs (
    id bigint PRIMARY KEY,
    owner_member_id bigint NOT NULL,
    trading_book_id bigint NOT NULL,
    import_session_id bigint NOT NULL CHECK (import_session_id > 0),
    ledger_revision_id uuid NOT NULL,
    ledger_content_hash char(64) NOT NULL,
    reconciliation_manifest_hash char(64) NOT NULL,
    quality_status varchar(40) NOT NULL
        CHECK (quality_status IN ('PENDING', 'ACCEPTABLE', 'ACCEPTABLE_WITH_EXCLUSIONS', 'REJECTED')),
    -- The canonical documents as pinned at admission; jsonb would not keep their bytes.
    analytics_version_set_json text NOT NULL,
    analytics_version_set_hash char(64) NOT NULL,
    analysis_config_json text NOT NULL,
    analysis_config_hash char(64) NOT NULL,
    logical_key char(64) NOT NULL,
    publish_as_latest boolean NOT NULL,
    -- The deletion generations observed at admission. Neither is part of the logical key.
    session_deletion_generation bigint NOT NULL CHECK (session_deletion_generation >= 0),
    book_deletion_generation bigint NOT NULL CHECK (book_deletion_generation >= 0),
    status varchar(20) NOT NULL CHECK (status IN ('PENDING', 'RUNNING', 'COMPLETED', 'FAILED')),
    progress_stage varchar(40) NOT NULL CHECK (progress_stage IN
        ('QUEUED', 'DISPATCHING', 'RECONSTRUCTING_REVIEW_UNITS', 'CALCULATING_METRICS',
         'BUILDING_EVIDENCE', 'PERSISTING_RESULT', 'TERMINAL')),
    failure_code varchar(100),
    failure_retryable boolean,
    retry_of_run_id bigint REFERENCES trading_analysis_runs(id),
    preparation_deadline_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    version bigint NOT NULL CHECK (version >= 0),
    CHECK ((status = 'FAILED') = (failure_code IS NOT NULL)),
    CHECK ((failure_code IS NULL) = (failure_retryable IS NULL)),
    CHECK ((status IN ('COMPLETED', 'FAILED')) = (completed_at IS NOT NULL)),
    CHECK ((status IN ('COMPLETED', 'FAILED')) = (progress_stage = 'TERMINAL')),
    FOREIGN KEY (id, owner_member_id, trading_book_id)
        REFERENCES trading_analysis_run_identities(id, owner_member_id, trading_book_id),
    FOREIGN KEY (ledger_revision_id, trading_book_id) REFERENCES trading_ledger_revisions(id, trading_book_id)
);

-- At most one Run of a logical execution is in progress or completed; failed Runs stay.
CREATE UNIQUE INDEX trading_analysis_runs_live_logical_key
    ON trading_analysis_runs (logical_key) WHERE status <> 'FAILED';
CREATE INDEX trading_analysis_runs_failed_logical_key
    ON trading_analysis_runs (logical_key, created_at DESC, id DESC) WHERE status = 'FAILED';

CREATE TABLE trading_analysis_dispatches (
    run_id bigint PRIMARY KEY REFERENCES trading_analysis_runs(id),
    status varchar(20) NOT NULL CHECK (status IN ('PENDING')),
    next_attempt_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

-- The key namespace is the owner and runTradingAnalysis. run_id is NULL only inside
-- the admission transaction that claims the key.
CREATE TABLE trading_analysis_run_keys (
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    request_key varchar(128) NOT NULL,
    run_id bigint REFERENCES trading_analysis_runs(id),
    PRIMARY KEY (owner_member_id, request_key)
);
