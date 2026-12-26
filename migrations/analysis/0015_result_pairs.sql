-- The pairs of the exposure Metric, read a page at a time (ADR-107).
-- Apply after 0012. Releases that receive or read results need it, and so do deletion Workers from this release.
-- No environment applies it yet.

CREATE TABLE trading_analysis_result_pairs (
    run_id bigint NOT NULL REFERENCES trading_analysis_results(run_id),
    -- The place of the pair in the verified payload, whose order is the one of the contract: lossId, entryId and
    -- currency in UTF-16 code units.
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    -- The public form of the pair; jsonb would not keep its bytes.
    pair_json text NOT NULL,
    PRIMARY KEY (run_id, ordinal)
);
