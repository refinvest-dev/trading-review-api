package deletionworkset

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ErrDependentRevision reports a Revision outside the captured set that depends
// on the Session being purged.
var ErrDependentRevision = errors.New("another Revision depends on the deleted ImportSession")

// SessionPrimaryRows removes one ImportSession from a Book that stays. Records
// are selected by the Session's evidence, never by Book, because another
// Session can hold the same record ID.
type SessionPrimaryRows struct {
	pool  *pgxpool.Pool
	scope *database.Scope
	rows  []primaryRelation
}

const (
	capturedRecords = `(trading_book_id,source_evidence_snapshot_id) IN (
    SELECT trading_book_id,snapshot_id FROM trading_source_evidence_snapshots
    WHERE import_session_id IN ` + CapturedSessionIDs + `)`
	sessionBookID = `(SELECT book_id FROM trading_deletion_session_tasks WHERE request_id=$1)`
)

func SessionPrimary(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope) (SessionPrimaryRows, error) {
	var hasNativeOrigins bool
	err := scope.Scan(ctx, pool, `SELECT to_regclass('trading_import_pin_origins') IS NOT NULL`, nil, &hasNativeOrigins)
	if err != nil {
		return SessionPrimaryRows{}, err
	}

	rows := []primaryRelation{
		{"trading_ledger_analytics_supplement", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_allocations", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_revision_records", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_review_units", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_revisions", "id IN " + purgeRevisionIDs + " AND import_session_id IN " + CapturedSessionIDs},
		// The evidence rows select the records, so records go first.
		{"trading_records", capturedRecords},
		{"trading_source_evidence_snapshots", "import_session_id IN " + CapturedSessionIDs},
		{"trading_normalization_ack_dispatches", "run_id IN " + purgeRunIDs + " AND status<>'PENDING'"},
		{"trading_normalization_staged_items", "run_id IN " + purgeRunIDs},
		{"trading_normalization_result_staging", "run_id IN " + purgeRunIDs},
		{"trading_normalization_audit", "run_id IN " + purgeRunIDs},
		{"trading_normalization_dispatches", "id IN " + purgeDispatchIDs + " AND run_id IN " + purgeRunIDs},
		{"trading_normalization_attempts", "run_id IN " + purgeRunIDs},
		{"trading_normalization_runs", "id IN " + purgeRunIDs + " AND import_session_id IN " + CapturedSessionIDs},
		{"trading_artifact_read_grants", "session_id IN " + CapturedSessionIDs},
		{"trading_source_artifacts", "id IN " + purgeArtifactIDs + " AND import_session_id IN " + CapturedSessionIDs},
	}
	if hasNativeOrigins {
		rows = append(rows, primaryRelation{"trading_import_pin_origins", "session_id IN " + CapturedSessionIDs})
	}
	rows = append(rows, primaryRelation{"trading_import_sessions", "id IN " + CapturedSessionIDs})

	return SessionPrimaryRows{pool: pool, scope: scope, rows: rows}, nil
}

// Delete runs under the Session request's authority with the Book locked, after
// the caller has compared the captured identities against the live rows.
func (r SessionPrimaryRows) Delete(ctx context.Context, requestID int64) error {
	var dependent bool
	if err := r.scope.Scan(ctx, r.pool, dependentRevisions, []any{requestID}, &dependent); err != nil {
		return err
	}
	if dependent {
		return ErrDependentRevision
	}

	for _, query := range []string{repointLatestRevision, clearSessionReferences} {
		if _, err := r.scope.Exec(ctx, r.pool, query, requestID); err != nil {
			return err
		}
	}
	for _, row := range r.rows {
		if _, err := r.scope.Exec(ctx, r.pool, "DELETE FROM "+row.table+" WHERE "+row.where, requestID); err != nil {
			return err
		}
	}

	return nil
}

func (r SessionPrimaryRows) Absent(ctx context.Context, requestID int64) (bool, error) {
	var query strings.Builder
	query.WriteString(sessionPrimaryAbsence)
	for _, row := range r.rows {
		// ACK envelopes are retained control data and can be acknowledged
		// after the primary removal commits.
		if row.table == "trading_normalization_ack_dispatches" {
			continue
		}
		query.WriteString(" AND NOT EXISTS (SELECT 1 FROM " + row.table + " WHERE " + row.where + ")")
	}

	var absent bool
	err := r.scope.Scan(ctx, r.pool, query.String(), []any{requestID}, &absent)
	return absent, err
}

const dependentRevisions = `
SELECT EXISTS (
    SELECT 1 FROM trading_ledger_revision_records m
    JOIN trading_source_evidence_snapshots e
        ON e.trading_book_id=m.trading_book_id AND e.snapshot_id=m.source_evidence_snapshot_id
    WHERE e.import_session_id IN ` + CapturedSessionIDs + ` AND m.revision_id NOT IN ` + purgeRevisionIDs + `
)`

// The latest pointer moves only when it names a removed Revision. It takes the
// highest remaining number, or null.
const repointLatestRevision = `
UPDATE trading_books b
SET latest_ledger_revision_id=(
        SELECT v.id FROM trading_ledger_revisions v
        WHERE v.trading_book_id=b.id AND v.id NOT IN ` + purgeRevisionIDs + `
        ORDER BY v.revision_number DESC LIMIT 1),
    version=b.version+1,updated_at=GREATEST(b.updated_at,statement_timestamp())
WHERE b.id=` + sessionBookID + ` AND b.latest_ledger_revision_id IN ` + purgeRevisionIDs

const clearSessionReferences = `
UPDATE trading_import_sessions SET active_normalization_run_id=NULL,created_ledger_revision_id=NULL
WHERE id IN ` + CapturedSessionIDs + `
  AND (active_normalization_run_id IS NOT NULL OR created_ledger_revision_id IS NOT NULL)`

const sessionPrimaryAbsence = `
SELECT NOT EXISTS (
    SELECT 1 FROM trading_deletion_requests r JOIN trading_deletion_session_tasks t ON t.request_id=r.id
    WHERE r.id=$1 AND NOT EXISTS (
        SELECT 1 FROM trading_deleted_resources d WHERE d.owner_member_id=r.owner_member_id
            AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=t.session_id
    )
)
AND NOT EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE import_session_id IN ` + CapturedSessionIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_normalization_runs WHERE import_session_id IN ` + CapturedSessionIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates WHERE import_session_id IN ` + CapturedSessionIDs + `)`
