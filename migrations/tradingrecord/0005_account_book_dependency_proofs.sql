-- Verification records refer to the original Book receipt. Its evidence stays
-- on the Book request and is rechecked when the Account consumes it.
CREATE TABLE trading_account_deletion_book_proofs (
    request_id bigint NOT NULL,
    book_id bigint NOT NULL,
    account_generation bigint NOT NULL CHECK (account_generation > 0),
    book_request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    book_generation bigint NOT NULL CHECK (book_generation > 0),
    book_version bigint NOT NULL CHECK (book_version > 0),
    book_completed_at timestamptz NOT NULL CHECK (isfinite(book_completed_at)),
    verified_at timestamptz NOT NULL CHECK (isfinite(verified_at) AND verified_at >= book_completed_at),
    PRIMARY KEY (request_id,book_id),
    FOREIGN KEY (request_id,book_id) REFERENCES trading_account_deletion_books(request_id,book_id)
);
