-- The Reprocessing Runs of a Book and the work list of a Book deletion. Every Session, Book and Account deletion reads
-- them, even while no release starts a Reprocessing Run. Apply after 0011, whose function guards the identities. No
-- environment applies it yet.
CREATE TABLE trading_reprocessing_run_identities (
    id bigint PRIMARY KEY CHECK (id > 0),
    owner_member_id bigint NOT NULL,
    trading_book_id bigint NOT NULL,
    FOREIGN KEY (trading_book_id, owner_member_id) REFERENCES trading_books(id, owner_member_id)
);

CREATE INDEX trading_reprocessing_run_identities_book_idx
    ON trading_reprocessing_run_identities (owner_member_id, trading_book_id, id);

CREATE TRIGGER trading_reprocessing_run_identity_guard
    BEFORE INSERT OR UPDATE OF id, owner_member_id, trading_book_id ON trading_reprocessing_run_identities
    FOR EACH ROW EXECUTE FUNCTION lock_trading_book_for_run_identity();

CREATE TABLE trading_reprocessing_book_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0),
    trading_book_id bigint NOT NULL CHECK (trading_book_id > 0),
    deletion_generation bigint NOT NULL CHECK (deletion_generation > 0),
    run_count bigint NOT NULL CHECK (run_count >= 0)
);

-- The workset keeps the original Run IDs after the owning module purges its identities.
CREATE TABLE trading_reprocessing_book_deletion_tasks (
    request_id bigint NOT NULL REFERENCES trading_reprocessing_book_deletion_worksets(request_id),
    run_id bigint NOT NULL CHECK (run_id > 0),
    PRIMARY KEY (request_id, run_id)
);
