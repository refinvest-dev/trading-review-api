ALTER TABLE trading_import_sessions
    ADD COLUMN status text NOT NULL DEFAULT 'RECEIVED',
    ADD COLUMN deletion_pending boolean NOT NULL DEFAULT false,
    ADD COLUMN version bigint NOT NULL DEFAULT 0,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN active_normalization_run_id uuid,
    ADD COLUMN failure_code text,
    ADD COLUMN failure_retryable boolean,
    ADD COLUMN failure_user_action text,
    ADD COLUMN failure_occurred_at timestamptz;
ALTER TABLE trading_source_artifacts
    ADD COLUMN retention_status text NOT NULL DEFAULT 'ACTIVE',
    ADD COLUMN version bigint NOT NULL DEFAULT 0;
ALTER TABLE trading_normalization_runs
    ADD COLUMN input_json jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN status text NOT NULL DEFAULT 'PUBLISHED',
    ADD COLUMN version bigint NOT NULL DEFAULT 0,
    ADD COLUMN last_failure_code text,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN completed_at timestamptz;
ALTER TABLE trading_normalization_dispatches
    ADD COLUMN status text NOT NULL DEFAULT 'SUBMITTED',
    ADD COLUMN lease_owner uuid,
    ADD COLUMN lease_expires_at timestamptz,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
CREATE TABLE trading_artifact_read_grants (
    token_hash text PRIMARY KEY, artifact_id bigint NOT NULL REFERENCES trading_source_artifacts(id),
    logical_job_id uuid NOT NULL, session_id bigint NOT NULL REFERENCES trading_import_sessions(id)
);

INSERT INTO trading_source_artifacts (id,import_session_id,object_key,artifact_role)
VALUES (203,101,'sibling-raw','POSITION_HISTORY');
UPDATE trading_normalization_runs SET status='RUNNING',input_json=
    '{"artifacts":[{"artifactId":201,"role":"TRADE_HISTORY"},{"artifactId":203,"role":"POSITION_HISTORY"}]}'
WHERE id='00000000-0000-0000-0000-000000000301';
UPDATE trading_import_sessions SET status='VALIDATING',active_normalization_run_id='00000000-0000-0000-0000-000000000301'
WHERE id=101;
INSERT INTO trading_normalization_runs (id,import_session_id,trading_book_id,owner_member_id,attempt_token,
    compute_job_id,deletion_generation,input_json,status)
VALUES ('00000000-0000-0000-0000-000000000303',101,9223372036854775807,9007199254740993,
    '00000000-0000-0000-0000-000000000404','sibling-job',3,
    '{"artifacts":[{"artifactId":203,"role":"POSITION_HISTORY"}]}','PUBLISHED');
INSERT INTO trading_normalization_dispatches(id,run_id,compute_key,status)
VALUES ('00000000-0000-0000-0000-000000000602','00000000-0000-0000-0000-000000000303',repeat('b',64),'RESULT_READY');
INSERT INTO trading_artifact_read_grants VALUES
    ('target',201,'00000000-0000-0000-0000-000000000601',101),
    ('same-run-sibling',203,'00000000-0000-0000-0000-000000000601',101),
    ('other-run-sibling',203,'00000000-0000-0000-0000-000000000602',101);
