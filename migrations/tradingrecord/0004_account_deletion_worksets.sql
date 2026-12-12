-- First-admission evidence survives Account, Book and Run removal.
CREATE TABLE trading_account_deletion_books (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    book_id bigint NOT NULL CHECK (book_id > 0),
    book_generation bigint NOT NULL CHECK (book_generation >= 0),
    live_at_admission boolean NOT NULL,
    independent_request_id bigint REFERENCES trading_deletion_requests(id),
    requires_recovery boolean NOT NULL,
    PRIMARY KEY (request_id,book_id),
    CHECK (live_at_admission OR independent_request_id IS NOT NULL),
    CHECK (independent_request_id IS NULL OR (book_generation > 0 AND NOT requires_recovery))
);

-- This set records uncertainty, not ownership or permission to purge a Book.
CREATE TABLE trading_account_deletion_unresolved_books (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    unbound_request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    PRIMARY KEY (request_id,unbound_request_id)
);

CREATE TABLE trading_reprocessing_account_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    account_id bigint NOT NULL CHECK (account_id > 0),
    deletion_generation bigint NOT NULL CHECK (deletion_generation > 0),
    run_count bigint NOT NULL CHECK (run_count >= 0)
);

CREATE TABLE trading_reprocessing_account_deletion_tasks (
    request_id bigint NOT NULL REFERENCES trading_reprocessing_account_deletion_worksets(request_id),
    run_id bigint NOT NULL CHECK (run_id > 0),
    book_id bigint NOT NULL CHECK (book_id > 0),
    PRIMARY KEY (request_id,run_id)
);

CREATE INDEX trading_book_deletion_parents_account_idx
    ON trading_book_deletion_parents (owner_member_id,account_id,book_id);

-- Published Record projection for Analysis inventory under the Account lock.
CREATE VIEW trading_account_deletion_book_scope AS
SELECT id AS book_id,account_id,owner_member_id FROM trading_books;
