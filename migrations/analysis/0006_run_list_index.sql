-- The order of listTradingAnalysisRuns (ADR-102): createdAt descending, then Run ID ascending.
CREATE INDEX trading_analysis_runs_book_list_idx
    ON trading_analysis_runs (owner_member_id, trading_book_id, created_at DESC, id);
