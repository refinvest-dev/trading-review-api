-- Run identities carry no Revision link yet, so only an exact zero can be recorded.
-- The migration that adds the link also adds the task table and relaxes this check.
CREATE TABLE trading_analysis_session_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    session_id bigint NOT NULL CHECK (session_id > 0),
    deletion_generation bigint NOT NULL CHECK (deletion_generation > 0),
    run_count bigint NOT NULL CHECK (run_count = 0)
);
