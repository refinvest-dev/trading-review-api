package importcreate_test

// Owned disposable schema only. This is not an install/upgrade migration.
// txid columns are observation aids, not production fields or security proofs.
const importSchema = `
CREATE TABLE trading_idempotency (
    owner_member_id bigint NOT NULL REFERENCES members(id),
    operation_id varchar(80) NOT NULL,
    request_key varchar(128) NOT NULL,
    payload_fingerprint char(64) NOT NULL,
    resource_id bigint,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    txid bigint NOT NULL DEFAULT txid_current(),
    PRIMARY KEY (owner_member_id,operation_id,request_key)
);
CREATE TABLE trading_import_sessions (
    id bigint PRIMARY KEY,
    trading_book_id bigint NOT NULL,
    owner_member_id bigint NOT NULL,
    source_timezone varchar(100) NOT NULL,
    review_timezone varchar(100) NOT NULL,
    declared_position_mode varchar(20) NOT NULL CHECK (declared_position_mode='ONE_WAY'),
    data_policy_version varchar(100) NOT NULL,
    retention_policy varchar(100) NOT NULL,
    masking_policy_version varchar(100) NOT NULL,
    evidence_retention varchar(30) NOT NULL CHECK (evidence_retention='BOOK_LIFECYCLE'),
    deletion_policy_version varchar(100) NOT NULL,
    version_set_json text NOT NULL,
    status varchar(20) NOT NULL CHECK (
        status IN ('RECEIVED','VALIDATING','ACCEPTED','REJECTED','PROCESSING_FAILED')
    ),
    deletion_generation bigint NOT NULL DEFAULT 0 CHECK (deletion_generation>=0),
    deletion_pending boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    version bigint NOT NULL DEFAULT 0 CHECK (version>=0),
    txid bigint NOT NULL DEFAULT txid_current(),
    CONSTRAINT import_book_fk FOREIGN KEY (trading_book_id,owner_member_id)
        REFERENCES trading_books(id,owner_member_id),
    UNIQUE (id,owner_member_id)
);
`

// The pin tables and the column of the Session come from the migration. Only the observation aid is added.
const pinObservation = `
ALTER TABLE trading_import_pin_artifacts ADD COLUMN txid bigint NOT NULL DEFAULT txid_current();
ALTER TABLE trading_import_pin_origins ADD COLUMN txid bigint NOT NULL DEFAULT txid_current();
`
