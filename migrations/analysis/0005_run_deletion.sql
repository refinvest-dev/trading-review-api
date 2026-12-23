-- ImportSession, Book and Account deletion remove Analysis Runs (ADR-094, ADR-096, ADR-100, ADR-102).
-- Apply after 0004 and before running deletion admissions or Workers from this release.
ALTER TABLE trading_analysis_session_deletion_worksets
    DROP CONSTRAINT trading_analysis_session_deletion_worksets_run_count_check,
    ADD CONSTRAINT trading_analysis_session_deletion_worksets_run_count_check CHECK (run_count >= 0);

CREATE TABLE trading_analysis_session_deletion_tasks (
    request_id bigint NOT NULL REFERENCES trading_analysis_session_deletion_worksets(request_id),
    run_id bigint NOT NULL CHECK (run_id > 0),
    PRIMARY KEY (request_id, run_id)
);

-- A key outlives its Run, so the same key cannot start another Run. The deletion that removed the Run
-- clears run_id and leaves its own request here. No expiry is defined for such a key.
ALTER TABLE trading_analysis_run_keys
    ADD COLUMN deletion_request_id bigint REFERENCES trading_deletion_requests(id),
    ADD CONSTRAINT trading_analysis_run_keys_retired CHECK (run_id IS NULL OR deletion_request_id IS NULL);

CREATE INDEX trading_analysis_run_keys_run_idx
    ON trading_analysis_run_keys (run_id) WHERE run_id IS NOT NULL;
CREATE INDEX trading_analysis_runs_session_idx
    ON trading_analysis_runs (import_session_id, id);
CREATE INDEX trading_analysis_runs_retry_of_idx
    ON trading_analysis_runs (retry_of_run_id) WHERE retry_of_run_id IS NOT NULL;
