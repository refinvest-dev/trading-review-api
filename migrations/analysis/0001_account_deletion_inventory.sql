CREATE TABLE trading_analysis_account_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    account_id bigint NOT NULL CHECK (account_id > 0),
    deletion_generation bigint NOT NULL CHECK (deletion_generation > 0),
    run_count bigint NOT NULL CHECK (run_count >= 0)
);

CREATE TABLE trading_analysis_account_deletion_tasks (
    request_id bigint NOT NULL REFERENCES trading_analysis_account_deletion_worksets(request_id),
    run_id bigint NOT NULL CHECK (run_id > 0),
    book_id bigint NOT NULL CHECK (book_id > 0),
    PRIMARY KEY (request_id,run_id)
);
