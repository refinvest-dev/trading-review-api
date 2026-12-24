-- The Book's latest analysis pointer (ADR-102, D14-7, unit U8). Deletion Workers from this release need it, and
-- also analysis/0012. No environment applies it yet.

-- Record owns the pointer and Analysis owns the Run it names, so there is no foreign key between them. Deletion
-- moves or clears the pointer in the transaction that removes the Run.
ALTER TABLE trading_books
    ADD COLUMN latest_analysis_run_id bigint CHECK (latest_analysis_run_id > 0);
