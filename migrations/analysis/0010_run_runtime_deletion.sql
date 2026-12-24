-- The Compute absence evidence of the Analysis Runs a deletion captured (ADR-105 C2).
-- Deletion Workers from this release need it, and also 0007 to 0009. No environment applies it yet.

-- One request's evidence about one captured Run. runtime_checked_at is the last time the request asked, so that
-- a Run that stays pending does not keep the others waiting. runtime_verified_at is set only on ABSENT.
ALTER TABLE trading_analysis_book_deletion_tasks
    ADD COLUMN runtime_checked_at timestamptz,
    ADD COLUMN runtime_verified_at timestamptz;

ALTER TABLE trading_analysis_session_deletion_tasks
    ADD COLUMN runtime_checked_at timestamptz,
    ADD COLUMN runtime_verified_at timestamptz;

ALTER TABLE trading_analysis_account_deletion_tasks
    ADD COLUMN runtime_checked_at timestamptz,
    ADD COLUMN runtime_verified_at timestamptz;
