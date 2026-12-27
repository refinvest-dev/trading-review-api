package postgres

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/rawretention"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/revisionquality"
)

// All Scope, Session, Artifact, and Publication fields share one READ COMMITTED statement snapshot.
// Create holds the Member lock and supplies its Book. An independent read resolves the Book by Session ID.
const currentSessionSQL = `
WITH requested AS (
    SELECT $1::bigint AS owner_id, $2::bigint AS expected_book_id, $3::bigint AS session_id
), target AS (
    SELECT q.*, COALESCE(q.expected_book_id,s.trading_book_id) AS book_id,
        s.id AS found_session_id, s.deletion_pending,
        EXISTS (SELECT 1 FROM trading_deleted_resources d
                WHERE d.owner_member_id=q.owner_id AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=q.session_id)
            AS session_deleted
    FROM requested q
    LEFT JOIN trading_import_sessions s ON (s.id,s.owner_member_id)=(q.session_id,q.owner_id)
        AND (q.expected_book_id IS NULL OR s.trading_book_id=q.expected_book_id)
), current_scope AS (
    SELECT target.*, CASE
        WHEN target.expected_book_id IS NULL AND (target.deletion_pending OR target.session_deleted) THEN 'gone'
        WHEN target.expected_book_id IS NULL AND target.found_session_id IS NULL THEN 'missing'
        WHEN EXISTS (SELECT 1 FROM trading_deleted_resources d
                     WHERE d.owner_member_id=target.owner_id AND d.target_type='TRADING_BOOK' AND d.target_id=target.book_id)
            THEN 'gone'
        WHEN b.id IS NULL THEN 'missing'
        WHEN b.status<>'ACTIVE' OR a.status<>'ACTIVE' OR EXISTS (SELECT 1 FROM trading_deleted_resources d
                     WHERE d.owner_member_id=target.owner_id AND d.target_type='TRADING_ACCOUNT' AND d.target_id=b.account_id)
            THEN 'gone'
        WHEN a.id IS NULL OR a.venue<>b.venue THEN 'corrupt'
        WHEN target.deletion_pending OR target.session_deleted THEN 'gone'
        WHEN target.found_session_id IS NULL THEN 'missing'
        ELSE 'current' END AS state
    FROM target
    LEFT JOIN trading_books b ON (b.id,b.owner_member_id)=(target.book_id,target.owner_id)
    LEFT JOIN trading_accounts a ON (a.id,a.owner_member_id)=(b.account_id,b.owner_member_id)
)
SELECT c.state, CASE WHEN c.state='current' THEN ` + sessionProjectionSQL + ` END
FROM current_scope c
LEFT JOIN trading_import_sessions s ON (s.id,s.owner_member_id,s.trading_book_id)=(c.session_id,c.owner_id,c.book_id)
` + sessionPublicationJoinSQL

// Both reads project the full Session from the same stored fields and its own published Revision.
const sessionProjectionSQL = `jsonb_build_object(
    'ID',s.id::text,'TradingBookID',s.trading_book_id::text,
    'SourceTimezone',s.source_timezone,'ReviewTimezone',s.review_timezone,
    'DeclaredPositionMode',s.declared_position_mode,'Status',s.status,
    'DataPolicyVersion',s.data_policy_version,'RetentionPolicy',s.retention_policy,
    'MaskingPolicyVersion',s.masking_policy_version,'EvidenceRetention',s.evidence_retention,
    'DeletionPolicyVersion',s.deletion_policy_version,
    'VersionText',CASE WHEN octet_length(s.version_set_json)<=$5 THEN s.version_set_json END,
    'CreatedAt',s.created_at,'ValidationStartedAt',s.validation_started_at,
    'Failure',CASE WHEN s.failure_code IS NOT NULL THEN jsonb_build_object(
        'Code',s.failure_code,'Retryable',s.failure_retryable,'UserAction',s.failure_user_action,'OccurredAt',s.failure_occurred_at) END,
    'CompletedAt',COALESCE(r.published_at,s.failure_occurred_at),
    'CreatedLedgerRevisionID',r.id::text,
    'QualitySummary',CASE WHEN octet_length(r.quality_report_json::text)+octet_length(r.capability_json::text)<=$6
        AND jsonb_typeof(r.quality_report_json)='object' AND jsonb_typeof(r.capability_json)='array'
        THEN ` + revisionquality.Summary + ` END,
    'Artifacts',COALESCE((SELECT jsonb_agg(jsonb_build_object(
        'ID', d.id::text,'ImportSessionID',d.import_session_id::text,'Role',d.artifact_role,'Filename',d.filename,
        'ContentType',d.content_type,'ByteSize',d.byte_size,'SHA256',d.content_sha256,'DialectCandidate',d.dialect_candidate,
        'RetentionStatus',d.retention_status,'RawExpiresAt',d.raw_expires_at,'UploadedAt',d.uploaded_at,'DeletedAt',d.deleted_at,
        'RawReparseAvailable',` + rawretention.ReparseableAfter + `$4::timestamptz) ORDER BY d.id)
        FROM (SELECT * FROM trading_source_artifacts WHERE import_session_id=s.id ORDER BY id LIMIT 3) d), '[]'::jsonb)
    )`

const sessionPublicationJoinSQL = `LEFT JOIN trading_ledger_revisions r
    ON (r.id,r.import_session_id,r.trading_book_id)=(s.created_ledger_revision_id,s.id,s.trading_book_id)
    AND s.status='ACCEPTED'`
