-- Receiving the result of a completed Compute job (D14-2 and D14-3, unit U10).
-- Apply after 0012. Only releases that receive results need it. No environment applies it yet.

ALTER TABLE trading_analysis_dispatches
    -- Consecutive attempts to receive the result that did not finish. It has no limit: the payload's expiry ends
    -- them.
    ADD COLUMN result_failures integer NOT NULL DEFAULT 0 CHECK (result_failures >= 0),
    -- One complete download already had another length or hash than its descriptor. A second one fails the Run.
    ADD COLUMN result_transfer_mismatched boolean NOT NULL DEFAULT false,
    -- When Compute may drop the payload, as its descriptor said.
    ADD COLUMN result_expires_at timestamptz;

CREATE INDEX trading_analysis_dispatches_result_due ON trading_analysis_dispatches (next_attempt_at, run_id)
    WHERE status = 'RESULT_READY';
