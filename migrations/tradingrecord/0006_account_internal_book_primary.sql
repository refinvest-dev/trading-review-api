-- The original Account and Book identities remain available after Book removal.
CREATE TABLE trading_account_deletion_book_primary (
    request_id bigint NOT NULL,
    book_id bigint NOT NULL,
    account_generation bigint NOT NULL CHECK (account_generation > 0),
    book_generation bigint NOT NULL CHECK (book_generation >= 0),
    verified_at timestamptz NOT NULL CHECK (isfinite(verified_at)),
    PRIMARY KEY (request_id,book_id),
    FOREIGN KEY (request_id,book_id) REFERENCES trading_account_deletion_books(request_id,book_id)
);

-- Legacy captured Revision tasks only carry the Revision ID. Bind their
-- parent before the live Revision and Session are removed.
CREATE TABLE trading_account_deletion_revision_books (
    request_id bigint NOT NULL,
    revision_id uuid NOT NULL,
    book_id bigint NOT NULL,
    session_id bigint NOT NULL,
    PRIMARY KEY (request_id,revision_id),
    FOREIGN KEY (request_id,revision_id) REFERENCES trading_deletion_revision_tasks(request_id,revision_id),
    FOREIGN KEY (request_id,book_id) REFERENCES trading_account_deletion_books(request_id,book_id),
    FOREIGN KEY (request_id,session_id) REFERENCES trading_deletion_session_tasks(request_id,session_id)
);
