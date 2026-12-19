-- Apply after 0009 and before running Book or Account deletion admission from this release.
-- A parent request leaves a Session with its own unfinished request to that request.
CREATE TABLE trading_deletion_delegated_sessions (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    session_id bigint NOT NULL CHECK (session_id > 0),
    book_id bigint NOT NULL CHECK (book_id > 0),
    session_request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    session_generation bigint NOT NULL CHECK (session_generation > 0),
    artifact_count bigint NOT NULL CHECK (artifact_count >= 0),
    ledger_revision_count bigint NOT NULL CHECK (ledger_revision_count >= 0),
    PRIMARY KEY (request_id,session_id),
    CHECK (request_id <> session_request_id)
);

-- Run identities carry no Revision link yet, so only an exact zero can be recorded.
-- The migration that adds the link also adds the task table and relaxes this check.
CREATE TABLE trading_reprocessing_session_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    session_id bigint NOT NULL CHECK (session_id > 0),
    deletion_generation bigint NOT NULL CHECK (deletion_generation > 0),
    run_count bigint NOT NULL CHECK (run_count = 0)
);
