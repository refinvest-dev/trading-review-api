package postgres

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/revisionquality"
)

// parentState decides on the Book b and Account a of the owner $1. The deletion records are read as well as
// the rows, because an accepted deletion removes the rows later.
const parentState = `
    WHEN b.status<>'ACTIVE' OR a.status<>'ACTIVE' OR EXISTS (SELECT 1 FROM trading_deleted_resources d
        WHERE d.owner_member_id=$1 AND ((d.target_type='TRADING_BOOK' AND d.target_id=b.id)
            OR (d.target_type='TRADING_ACCOUNT' AND d.target_id=b.account_id))) THEN 'gone'
    WHEN a.id IS NULL OR a.venue<>b.venue THEN 'corrupt'`

const sessionDeleted = `(s.deletion_pending OR EXISTS (SELECT 1 FROM trading_deleted_resources d
    WHERE d.owner_member_id=$1 AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=s.id))`

const committedRead = `current_setting('transaction_isolation')='read committed'`

// facts projects the Revision r with its Session s and Run n. A row that is missing below shows as NULL or as
// a count that differs, never as a shorter answer. $3 bounds the quality report before it is transferred.
const facts = `jsonb_build_object(
    'ID',r.id::text,'BookID',r.trading_book_id::text,'SessionID',r.import_session_id::text,
    'SessionStatus',s.status,'DataPolicyVersion',s.data_policy_version,
    'RevisionNumber',r.revision_number,'InputSetHash',r.input_set_hash,
    'HashSpecificationVersion',r.input_hash_specification_version,
    'ContentHash',r.ledger_content_hash,'ManifestHash',r.reconciliation_manifest_hash,
    'Identity',r.input_identity_json-'targetVersionSet',
    'Normalizer',r.target_version_set_json->'normalizer','Reconstruction',r.target_version_set_json->'reconstruction',
    'Observations',r.coverage_json,'Capability',r.capability_json,
    'RecordCount',r.counts_json->'canonicalRecordCount','UnitCount',r.counts_json->'reviewUnitCount',
    'PublishedAt',r.published_at,'Terms',n.instrument_terms_json,
    'Records',(SELECT jsonb_build_object('Count',COALESCE(sum(g.rows),0),'Values',COALESCE(jsonb_agg(g.value),'[]'::jsonb))
        FROM (SELECT t.record_json->>'instrumentId' AS value,count(*) AS rows
            FROM trading_ledger_revision_records m
            LEFT JOIN trading_records t ON (t.trading_book_id,t.record_id,t.source_evidence_snapshot_id)
                =(m.trading_book_id,m.record_id,m.source_evidence_snapshot_id)
            WHERE m.revision_id=r.id GROUP BY 1) g),
    'Units',(SELECT jsonb_build_object('Count',COALESCE(sum(g.rows),0),'Values',COALESCE(jsonb_agg(g.value),'[]'::jsonb))
        FROM (SELECT u.unit_json->>'reconstructionStatus' AS value,count(*) AS rows
            FROM trading_ledger_review_units u WHERE u.revision_id=r.id GROUP BY 1) g))`

const quality = `CASE WHEN octet_length(r.quality_report_json::text)+octet_length(r.capability_json::text)<=$3
    THEN (` + revisionquality.Summary + `)::text END`

const publication = `
LEFT JOIN trading_import_sessions s ON (s.id,s.trading_book_id,s.owner_member_id)=(r.import_session_id,r.trading_book_id,$1)
LEFT JOIN trading_normalization_runs n ON (n.id,n.import_session_id)=(r.run_id,r.import_session_id)`

const getSQL = `
WITH target AS (
    SELECT r.id, CASE
    WHEN NOT ` + committedRead + ` THEN 'unavailable'
    WHEN b.id IS NULL THEN 'missing'` + parentState + `
    WHEN s.id IS NULL THEN 'corrupt'
    WHEN ` + sessionDeleted + ` THEN 'gone'
    ELSE 'current' END AS state
    FROM (SELECT 1) seed
    LEFT JOIN trading_ledger_revisions r ON r.id=$2::uuid
    LEFT JOIN trading_books b ON (b.id,b.owner_member_id)=(r.trading_book_id,$1)
    LEFT JOIN trading_accounts a ON (a.id,a.owner_member_id)=(b.account_id,b.owner_member_id)
    LEFT JOIN trading_import_sessions s ON (s.id,s.trading_book_id)=(r.import_session_id,r.trading_book_id)
)
SELECT g.state, CASE WHEN r.id IS NOT NULL THEN ` + facts + ` END, ` + quality + `
FROM target g LEFT JOIN trading_ledger_revisions r ON r.id=g.id AND g.state='current'` + publication

// The count and the page use the same visible rows of one statement snapshot. Only page rows are projected.
const listSQL = `
WITH guard AS (
    SELECT CASE
    WHEN NOT ` + committedRead + ` THEN 'unavailable'
    WHEN b.id IS NULL THEN CASE WHEN EXISTS (SELECT 1 FROM trading_deleted_resources d
        WHERE d.owner_member_id=$1 AND d.target_type='TRADING_BOOK' AND d.target_id=$2) THEN 'gone' ELSE 'missing' END` +
	parentState + `
    ELSE 'current' END AS state
    FROM (SELECT 1) seed
    LEFT JOIN trading_books b ON (b.id,b.owner_member_id)=($2,$1)
    LEFT JOIN trading_accounts a ON (a.id,a.owner_member_id)=(b.account_id,b.owner_member_id)
), visible AS NOT MATERIALIZED (
    SELECT r.id, r.revision_number
    FROM trading_ledger_revisions r CROSS JOIN guard g
    JOIN trading_import_sessions s ON s.id=r.import_session_id
    WHERE g.state='current' AND r.trading_book_id=$2 AND NOT ` + sessionDeleted + `
), total AS (
    SELECT count(*) AS n FROM visible
), page AS (
    SELECT id, revision_number FROM visible ORDER BY revision_number DESC LIMIT $5 OFFSET $4
)
SELECT g.state, total.n, CASE WHEN r.id IS NOT NULL THEN ` + facts + ` END, ` + quality + `
FROM guard g CROSS JOIN total LEFT JOIN page p ON true
LEFT JOIN trading_ledger_revisions r ON r.id=p.id` + publication + `
ORDER BY p.revision_number DESC`
