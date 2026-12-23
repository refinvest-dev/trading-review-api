-- The single-use reads Compute performs on the input files of a Run.
-- Apply after 0007. No environment applies it yet.

-- One read of one bound file. Consumed and expired rows stay until their Run is deleted. A deletion
-- removes these rows before the bindings, files and Runs they name.
CREATE TABLE trading_analysis_input_grants (
    -- SHA-256 of the token. The token itself is never stored.
    token_hash char(64) PRIMARY KEY CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    -- A grant exists only for a bound Run.
    run_id bigint NOT NULL REFERENCES trading_analysis_input_bindings(run_id),
    ledger_revision_id uuid NOT NULL,
    role varchar(40) NOT NULL CHECK (role IN ('ledgerRevisionContent', 'reconciliationManifest')),
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    attempt_token varchar(128) NOT NULL CHECK (attempt_token <> ''),
    -- The Run's execution fence (ADR-105 C1), not a Session or Book generation.
    deletion_generation bigint NOT NULL CHECK (deletion_generation >= 0),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    created_at timestamptz NOT NULL,
    CHECK (expires_at > created_at),
    FOREIGN KEY (ledger_revision_id, role) REFERENCES trading_analysis_input_files(revision_id, role)
);

CREATE INDEX trading_analysis_input_grants_run_idx ON trading_analysis_input_grants (run_id);
