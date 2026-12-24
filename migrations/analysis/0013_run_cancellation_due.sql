-- The due cancellations of closed Runs (D13-7, unit U7). Only this index is new: the columns are of 0011.
-- Apply after 0011. No environment applies it yet.

CREATE INDEX trading_analysis_dispatches_cancel_due ON trading_analysis_dispatches (cancel_next_at, run_id)
    WHERE cancel_next_at IS NOT NULL;
