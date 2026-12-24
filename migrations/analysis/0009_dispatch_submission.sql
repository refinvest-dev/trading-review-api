-- The Worker's claim, send fence and Compute job of a Dispatch (D9, unit U3).
-- Apply after 0004 and 0007. No environment applies it yet.

-- PENDING stays the phase that prepares the input files, so admission writes no new value.
ALTER TABLE trading_analysis_dispatches
    DROP CONSTRAINT trading_analysis_dispatches_status_check,
    ADD CONSTRAINT trading_analysis_dispatches_status_check CHECK (status IN
        ('PENDING', 'SUBMIT_READY', 'CREATE_UNKNOWN', 'CREATE_HELD', 'SUBMITTED', 'OBSOLETE', 'TERMINAL_FAILURE')),

    -- A claim raises the epoch and takes a new nonce. A result is stored only under both and the row version.
    ADD COLUMN claim_epoch bigint NOT NULL DEFAULT 0 CHECK (claim_epoch >= 0),
    ADD COLUMN lease_nonce uuid,
    ADD COLUMN lease_until timestamptz,
    ADD COLUMN version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),

    -- The retry budgets are separate and survive restarts and reclaims.
    ADD COLUMN budget_version varchar(40),
    ADD COLUMN prepare_failures integer NOT NULL DEFAULT 0 CHECK (prepare_failures >= 0),
    ADD COLUMN create_failures integer NOT NULL DEFAULT 0 CHECK (create_failures >= 0),
    ADD COLUMN unknown_resends integer NOT NULL DEFAULT 0 CHECK (unknown_resends >= 0),
    ADD COLUMN last_failure_code varchar(100),

    -- Fixed by the first intent to send. Every resend uses the same values; grants are not stored here.
    ADD COLUMN compute_key varchar(128),
    ADD COLUMN attempt_token varchar(128),
    ADD COLUMN max_payload_bytes bigint CHECK (max_payload_bytes > 0),
    ADD COLUMN result_schema_version varchar(60),
    ADD COLUMN result_hash_specification_version varchar(60),
    ADD COLUMN retry_policy_version varchar(60),
    -- The send fence: from this commit on, Compute may have the job.
    ADD COLUMN create_started_at timestamptz,

    ADD COLUMN job_id varchar(160),
    ADD COLUMN job_attempt integer,
    ADD COLUMN grant_revision bigint,
    ADD COLUMN job_created_at timestamptz,
    ADD COLUMN retry_cutoff_at timestamptz,

    ADD CONSTRAINT trading_analysis_dispatches_lease_check
        CHECK ((lease_nonce IS NULL) = (lease_until IS NULL)),
    ADD CONSTRAINT trading_analysis_dispatches_intent_check
        CHECK (num_nulls(compute_key, attempt_token, max_payload_bytes, result_schema_version,
            result_hash_specification_version, retry_policy_version) IN (0, 6)),
    ADD CONSTRAINT trading_analysis_dispatches_fence_check
        CHECK (create_started_at IS NULL OR compute_key IS NOT NULL),
    ADD CONSTRAINT trading_analysis_dispatches_phase_check
        CHECK (CASE
            WHEN status IN ('PENDING', 'SUBMIT_READY') THEN create_started_at IS NULL AND job_id IS NULL
            WHEN status IN ('CREATE_UNKNOWN', 'CREATE_HELD') THEN create_started_at IS NOT NULL AND job_id IS NULL
            WHEN status = 'SUBMITTED' THEN create_started_at IS NOT NULL AND job_id IS NOT NULL
            ELSE true
        END);

-- Each phase that a Worker claims has its own query over this index.
CREATE INDEX trading_analysis_dispatches_due ON trading_analysis_dispatches (status, next_attempt_at, run_id)
    WHERE status IN ('PENDING', 'SUBMIT_READY', 'CREATE_UNKNOWN');

-- The claim under which a binding was written; 0 is a preparation that no Worker claimed.
ALTER TABLE trading_analysis_input_bindings
    ADD COLUMN claim_epoch bigint NOT NULL DEFAULT 0 CHECK (claim_epoch >= 0);
