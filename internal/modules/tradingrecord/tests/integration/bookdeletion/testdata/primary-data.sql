-- Projection of the Core V3/V5/V8/V22 purge dependencies. Data is synthetic.
ALTER TABLE trading_books ADD FOREIGN KEY (latest_ledger_revision_id) REFERENCES trading_ledger_revisions(id);
ALTER TABLE trading_import_sessions ADD COLUMN created_ledger_revision_id uuid REFERENCES trading_ledger_revisions(id),
    ADD COLUMN IF NOT EXISTS active_normalization_run_id uuid;
ALTER TABLE trading_ledger_revisions ADD COLUMN run_id uuid REFERENCES trading_normalization_runs(id),
    ADD UNIQUE (id, trading_book_id);

CREATE TABLE trading_source_evidence_snapshots (
    trading_book_id bigint NOT NULL REFERENCES trading_books(id), snapshot_id text NOT NULL,
    import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    source_artifact_id bigint NOT NULL REFERENCES trading_source_artifacts(id),
    PRIMARY KEY (trading_book_id,snapshot_id)
);
CREATE TABLE trading_records (
    trading_book_id bigint NOT NULL REFERENCES trading_books(id), record_id text NOT NULL,
    source_evidence_snapshot_id text NOT NULL, PRIMARY KEY (trading_book_id,record_id,source_evidence_snapshot_id),
    FOREIGN KEY (trading_book_id,source_evidence_snapshot_id)
        REFERENCES trading_source_evidence_snapshots(trading_book_id,snapshot_id)
);
CREATE TABLE trading_ledger_revision_records (
    revision_id uuid NOT NULL, trading_book_id bigint NOT NULL, record_id text NOT NULL,
    source_evidence_snapshot_id text NOT NULL, PRIMARY KEY (revision_id,record_id),
    FOREIGN KEY (revision_id,trading_book_id) REFERENCES trading_ledger_revisions(id,trading_book_id),
    FOREIGN KEY (trading_book_id,record_id,source_evidence_snapshot_id)
        REFERENCES trading_records(trading_book_id,record_id,source_evidence_snapshot_id)
);
CREATE TABLE trading_ledger_review_units (
    revision_id uuid NOT NULL REFERENCES trading_ledger_revisions(id) ON DELETE CASCADE,
    review_unit_id text NOT NULL, PRIMARY KEY (revision_id,review_unit_id)
);
CREATE TABLE trading_ledger_allocations (
    revision_id uuid NOT NULL, record_id text NOT NULL, review_unit_id text NOT NULL,
    FOREIGN KEY (revision_id,record_id) REFERENCES trading_ledger_revision_records(revision_id,record_id),
    FOREIGN KEY (revision_id,review_unit_id) REFERENCES trading_ledger_review_units(revision_id,review_unit_id)
);
CREATE TABLE trading_ledger_analytics_supplement (
    revision_id uuid NOT NULL REFERENCES trading_ledger_revisions(id) ON DELETE CASCADE,
    review_unit_id text NOT NULL,
    FOREIGN KEY (revision_id,review_unit_id) REFERENCES trading_ledger_review_units(revision_id,review_unit_id)
);
CREATE TABLE trading_normalization_ack_dispatches (
    run_id uuid NOT NULL, status text NOT NULL, disposition text NOT NULL, PRIMARY KEY (run_id,status)
);
CREATE TABLE trading_normalization_result_staging (
    run_id uuid PRIMARY KEY REFERENCES trading_normalization_runs(id)
);
CREATE TABLE trading_normalization_staged_items (
    run_id uuid NOT NULL REFERENCES trading_normalization_result_staging(run_id) ON DELETE CASCADE
);
CREATE TABLE trading_normalization_audit (run_id uuid NOT NULL REFERENCES trading_normalization_runs(id));
CREATE TABLE trading_artifact_read_grants (
    session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    artifact_id bigint NOT NULL REFERENCES trading_source_artifacts(id)
);

UPDATE trading_ledger_revisions r SET run_id=n.id
FROM trading_normalization_runs n WHERE n.import_session_id=r.import_session_id;
UPDATE trading_books b SET latest_ledger_revision_id=r.id FROM trading_ledger_revisions r WHERE r.trading_book_id=b.id;
UPDATE trading_import_sessions s SET created_ledger_revision_id=r.id,active_normalization_run_id=r.run_id
FROM trading_ledger_revisions r WHERE r.import_session_id=s.id;
INSERT INTO trading_source_evidence_snapshots
SELECT DISTINCT ON (s.id) s.trading_book_id,'source',s.id,a.id FROM trading_import_sessions s JOIN trading_source_artifacts a ON a.import_session_id=s.id
ORDER BY s.id,a.id;
INSERT INTO trading_records SELECT trading_book_id,'record',snapshot_id FROM trading_source_evidence_snapshots;
INSERT INTO trading_ledger_revision_records SELECT id,trading_book_id,'record','source' FROM trading_ledger_revisions;
INSERT INTO trading_ledger_review_units SELECT id,'unit' FROM trading_ledger_revisions;
INSERT INTO trading_ledger_allocations SELECT id,'record','unit' FROM trading_ledger_revisions;
INSERT INTO trading_ledger_analytics_supplement SELECT id,'unit' FROM trading_ledger_revisions;
INSERT INTO trading_normalization_ack_dispatches SELECT id,'PENDING','PERSISTED' FROM trading_normalization_runs;
INSERT INTO trading_normalization_ack_dispatches SELECT id,'ACKNOWLEDGED','DISCARDED_STALE' FROM trading_normalization_runs;
INSERT INTO trading_normalization_result_staging SELECT id FROM trading_normalization_runs;
INSERT INTO trading_normalization_staged_items SELECT id FROM trading_normalization_runs;
INSERT INTO trading_normalization_audit SELECT id FROM trading_normalization_runs;
INSERT INTO trading_artifact_read_grants SELECT import_session_id,id FROM trading_source_artifacts;
