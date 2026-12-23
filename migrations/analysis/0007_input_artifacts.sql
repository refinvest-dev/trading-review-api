-- The two input files of an analysis and the binding of a Run to them (ADR-105 C4).
-- Apply after 0004. No environment applies it yet.

-- One file of a published Revision. Its bytes depend on the Revision alone, so every Run of
-- the Revision shares the row and the encrypted file. The rows keep the Revision from being
-- removed until the deletion that removes it has removed the files and these rows.
CREATE TABLE trading_analysis_input_files (
    revision_id uuid NOT NULL REFERENCES trading_ledger_revisions(id),
    role varchar(40) NOT NULL CHECK (role IN ('ledgerRevisionContent', 'reconciliationManifest')),
    media_type varchar(100) NOT NULL CHECK (media_type <> ''),
    -- The plaintext; the stored file is encrypted.
    byte_size bigint NOT NULL CHECK (byte_size > 0),
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    key_version varchar(80) NOT NULL CHECK (key_version <> ''),
    -- The file's data key, only ever stored wrapped: nonce, ciphertext and tag.
    wrapped_dek bytea NOT NULL CHECK (octet_length(wrapped_dek) = 60),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (revision_id, role)
);

ALTER TABLE trading_analysis_runs
    ADD CONSTRAINT trading_analysis_runs_revision_key UNIQUE (id, ledger_revision_id);

-- Both files are bound by one row, so a Run has both or neither. It is written once.
CREATE TABLE trading_analysis_input_bindings (
    run_id bigint PRIMARY KEY,
    ledger_revision_id uuid NOT NULL,
    ledger_role varchar(40) NOT NULL DEFAULT 'ledgerRevisionContent'
        CHECK (ledger_role = 'ledgerRevisionContent'),
    manifest_role varchar(40) NOT NULL DEFAULT 'reconciliationManifest'
        CHECK (manifest_role = 'reconciliationManifest'),
    ledger_reference_id varchar(100) NOT NULL CHECK (ledger_reference_id <> ''),
    manifest_reference_id varchar(100) NOT NULL CHECK (manifest_reference_id <> ''),
    -- The text analysisInputHash is computed over; jsonb would not keep its bytes.
    input_identity_json text NOT NULL,
    analysis_input_hash char(64) NOT NULL CHECK (analysis_input_hash ~ '^[0-9a-f]{64}$'),
    capability_snapshot text[] NOT NULL,
    bound_at timestamptz NOT NULL,
    FOREIGN KEY (run_id, ledger_revision_id) REFERENCES trading_analysis_runs(id, ledger_revision_id),
    FOREIGN KEY (ledger_revision_id, ledger_role) REFERENCES trading_analysis_input_files(revision_id, role),
    FOREIGN KEY (ledger_revision_id, manifest_role) REFERENCES trading_analysis_input_files(revision_id, role)
);
