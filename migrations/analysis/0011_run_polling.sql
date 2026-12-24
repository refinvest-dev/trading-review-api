-- Polling the confirmed Compute job of a Dispatch and the end of that job (D13, unit U6).
-- Apply after 0009. Releases from this one need it: submission also writes grant_expires_at.
-- No environment applies it yet.

ALTER TABLE trading_analysis_dispatches
    DROP CONSTRAINT trading_analysis_dispatches_status_check,
    ADD CONSTRAINT trading_analysis_dispatches_status_check CHECK (status IN
        ('PENDING', 'SUBMIT_READY', 'CREATE_UNKNOWN', 'CREATE_HELD', 'SUBMITTED', 'RESULT_READY', 'POLL_HELD',
         'PUBLISHED', 'OBSOLETE', 'TERMINAL_FAILURE')),

    -- attempt_token is the token grants are issued for. This one is the token the last status answer confirmed.
    ADD COLUMN compute_attempt_token varchar(128),
    -- When the grant pair of the last send expires, and the grant revision an unconfirmed grant update expected.
    ADD COLUMN grant_expires_at timestamptz,
    ADD COLUMN update_expected_revision bigint CHECK (update_expected_revision >= 0),

    -- Consecutive status calls without a usable answer. It survives restarts and has no limit.
    ADD COLUMN poll_failures integer NOT NULL DEFAULT 0 CHECK (poll_failures >= 0),
    ADD COLUMN last_polled_at timestamptz,

    -- What Compute reported for a completed job. Publication fetches this payload and no other.
    ADD COLUMN terminal_payload_id varchar(160),
    ADD COLUMN terminal_result_hash char(64),

    -- A job that this service closed the Run of while it was still running. cancel_next_at is its due time.
    ADD COLUMN cancel_attempts integer NOT NULL DEFAULT 0 CHECK (cancel_attempts >= 0),
    ADD COLUMN cancel_next_at timestamptz,

    DROP CONSTRAINT trading_analysis_dispatches_phase_check,
    ADD CONSTRAINT trading_analysis_dispatches_phase_check
        CHECK (CASE
            WHEN status IN ('PENDING', 'SUBMIT_READY') THEN create_started_at IS NULL AND job_id IS NULL
            WHEN status IN ('CREATE_UNKNOWN', 'CREATE_HELD') THEN create_started_at IS NOT NULL AND job_id IS NULL
            WHEN status IN ('SUBMITTED', 'RESULT_READY', 'POLL_HELD', 'PUBLISHED')
                THEN create_started_at IS NOT NULL AND job_id IS NOT NULL
            ELSE true
        END),
    ADD CONSTRAINT trading_analysis_dispatches_result_check
        CHECK ((terminal_payload_id IS NULL) = (terminal_result_hash IS NULL)
            AND (status NOT IN ('RESULT_READY', 'PUBLISHED') OR terminal_payload_id IS NOT NULL));

-- Polling claims SUBMITTED, so the due index of the claimed phases has it too.
DROP INDEX trading_analysis_dispatches_due;
CREATE INDEX trading_analysis_dispatches_due ON trading_analysis_dispatches (status, next_attempt_at, run_id)
    WHERE status IN ('PENDING', 'SUBMIT_READY', 'CREATE_UNKNOWN', 'SUBMITTED');
