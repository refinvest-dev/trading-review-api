-- The storage of one Analysis result and the outbox of its Compute acknowledgement (D14-1, D14-6, unit U8).
-- Apply after 0011. Deletion Workers from this release need it, and also tradingrecord/0012.
-- No release writes these tables yet. No environment applies it yet.

-- One result per Run. Readers use only the PUBLISHED one of a COMPLETED Run.
CREATE TABLE trading_analysis_results (
    run_id bigint PRIMARY KEY REFERENCES trading_analysis_runs(id),
    result_id bigint NOT NULL UNIQUE CHECK (result_id > 0),
    status varchar(12) NOT NULL CHECK (status IN ('STAGING', 'SEALED', 'PUBLISHED')),
    -- The claim of the Dispatch under which this stage was written.
    claim_epoch bigint NOT NULL CHECK (claim_epoch >= 0),

    -- What the descriptor reported, checked before the first byte of the payload was read.
    payload_id varchar(160) NOT NULL,
    byte_size bigint NOT NULL CHECK (byte_size > 0),
    payload_sha256 char(64) NOT NULL,
    result_hash char(64) NOT NULL,
    evidence_hash char(64) NOT NULL,
    counts_json text NOT NULL,
    section_digests_json text NOT NULL,
    result_schema_version varchar(60) NOT NULL,
    result_hash_specification_version varchar(60) NOT NULL,

    created_at timestamptz NOT NULL,
    published_at timestamptz,
    CHECK ((status = 'PUBLISHED') = (published_at IS NOT NULL))
);

-- The verified payload as received, in pieces of at most 1 MiB.
CREATE TABLE trading_analysis_result_chunks (
    run_id bigint NOT NULL REFERENCES trading_analysis_results(run_id),
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 1048576),
    PRIMARY KEY (run_id, ordinal)
);

-- The rows below are derived from the payload for reading. A sort_key is the ID in UTF-16BE: bytea order is then
-- the contract's order, which the C collation does not give outside the basic plane.
CREATE TABLE trading_analysis_result_metrics (
    run_id bigint NOT NULL REFERENCES trading_analysis_results(run_id),
    metric_id text NOT NULL,
    -- The public projection of the Metric; jsonb would not keep its bytes.
    projection_json text NOT NULL,
    PRIMARY KEY (run_id, metric_id)
);

CREATE TABLE trading_analysis_result_memberships (
    run_id bigint NOT NULL REFERENCES trading_analysis_results(run_id),
    membership_id text NOT NULL,
    sort_key bytea NOT NULL,
    metric_id text NOT NULL,
    role varchar(24) NOT NULL CHECK (role IN ('SUBJECT', 'COMPARISON', 'EXCLUDED', 'RELATION_CANDIDATE',
        'RELATED_ENTRY', 'PRIOR_BASELINE', 'SELECTION_BOUNDARY')),
    review_unit_id text NOT NULL,
    exclusion_reason text CHECK (exclusion_reason IS NULL OR role = 'EXCLUDED'),
    PRIMARY KEY (run_id, membership_id),
    UNIQUE (run_id, sort_key)
);

-- A Metric reads the count and the first page of its own memberships.
CREATE INDEX trading_analysis_result_memberships_metric
    ON trading_analysis_result_memberships (run_id, metric_id, sort_key);

CREATE TABLE trading_analysis_result_units (
    run_id bigint NOT NULL REFERENCES trading_analysis_results(run_id),
    review_unit_id text NOT NULL,
    sort_key bytea NOT NULL,
    -- True when an outcome classification names the unit: the set a list without filters reads.
    classified boolean NOT NULL,
    PRIMARY KEY (run_id, review_unit_id),
    UNIQUE (run_id, sort_key)
);

-- The acknowledgement decided in the transaction that published or discarded a result. It refers to the Run, not
-- to the result: a discarded result has no rows.
CREATE TABLE trading_analysis_result_acks (
    run_id bigint NOT NULL REFERENCES trading_analysis_runs(id),
    attempt_token varchar(128) NOT NULL,
    job_id varchar(160) NOT NULL,
    disposition varchar(20) NOT NULL CHECK (disposition IN ('PERSISTED', 'DISCARDED_STALE')),
    -- Every send uses this key and these bytes.
    ack_key varchar(128) NOT NULL UNIQUE,
    body_json text NOT NULL,
    -- From then on a 404 or 410 closes the item as EXPIRED.
    payload_expires_at timestamptz NOT NULL,

    status varchar(12) NOT NULL CHECK (status IN ('PENDING', 'ACKED', 'EXPIRED', 'HELD')),
    claim_epoch bigint NOT NULL DEFAULT 0 CHECK (claim_epoch >= 0),
    lease_nonce uuid,
    lease_until timestamptz,
    failures integer NOT NULL DEFAULT 0 CHECK (failures >= 0),
    last_failure_code varchar(100),
    next_attempt_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (run_id, attempt_token),
    CHECK ((lease_nonce IS NULL) = (lease_until IS NULL))
);

CREATE INDEX trading_analysis_result_acks_due
    ON trading_analysis_result_acks (next_attempt_at, run_id) WHERE status = 'PENDING';

-- The completed Run a Book's latest pointer takes when the one it named is deleted (D14-7).
CREATE INDEX trading_analysis_runs_latest_idx
    ON trading_analysis_runs (trading_book_id, ledger_revision_id, created_at DESC, id DESC)
    WHERE status = 'COMPLETED' AND publish_as_latest;
