-- Apply after the Core deletion baseline, before enabling Book deletion.
-- Retain the original relation independently of the live Book and Account rows.
CREATE TABLE trading_book_deletion_parents (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    account_id bigint NOT NULL CHECK (account_id > 0),
    book_id bigint NOT NULL CHECK (book_id > 0),
    deletion_generation bigint NOT NULL CHECK (deletion_generation > 0)
);
