package deletionworkset

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BookPrimaryRows contains the fixed Record tables and the captured selectors
// used for both an independent Book and the internal Books of an Account.
type BookPrimaryRows struct {
	pool    *pgxpool.Pool
	scope   *database.Scope
	bookIDs string
	rows    []primaryRelation
}

func BookPrimary(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope) (BookPrimaryRows, error) {
	return loadPrimaryRows(ctx, pool, scope, singleBookIDs)
}

func InternalBookPrimary(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope) (BookPrimaryRows, error) {
	return loadPrimaryRows(ctx, pool, scope, internalBookIDs)
}

const internalBookIDs = `(SELECT book_id FROM trading_account_deletion_books
WHERE request_id=$1 AND live_at_admission AND NOT requires_recovery AND independent_request_id IS NULL)`

const (
	singleBookIDs      = `(SELECT target_id FROM trading_deletion_requests WHERE id=$1)`
	CapturedSessionIDs = `(SELECT session_id FROM trading_deletion_session_tasks WHERE request_id=$1)`
	purgeArtifactIDs   = `(SELECT artifact_id FROM trading_deletion_object_tasks WHERE request_id=$1)`
	purgeRevisionIDs   = `(SELECT revision_id FROM trading_deletion_revision_tasks WHERE request_id=$1)`
	purgeRunIDs        = `(SELECT run_id FROM trading_deletion_runtime_tasks WHERE request_id=$1)`
	purgeDispatchIDs   = `(SELECT dispatch_id FROM trading_deletion_dispatch_tasks WHERE request_id=$1)`
)

// All identifiers here are static schema names. Predicates are shared by the
// deletes and the final absence query so each removed relation has a proof.
type primaryRelation struct {
	table string
	where string
}

func loadPrimaryRows(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, bookIDs string) (BookPrimaryRows, error) {
	var hasNativeOrigins bool
	err := scope.Scan(ctx, pool, `SELECT to_regclass('trading_import_pin_origins') IS NOT NULL`, nil, &hasNativeOrigins)
	if err != nil {
		return BookPrimaryRows{}, err
	}

	rows := []primaryRelation{
		{"trading_ledger_analytics_supplement", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_allocations", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_revision_records", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_review_units", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_revisions", "id IN " + purgeRevisionIDs + " AND trading_book_id IN " + bookIDs},
		{"trading_records", "trading_book_id IN " + bookIDs},
		{"trading_source_evidence_snapshots", "trading_book_id IN " + bookIDs +
			" AND import_session_id IN " + CapturedSessionIDs + " AND source_artifact_id IN " + purgeArtifactIDs},
		{"trading_normalization_ack_dispatches", "run_id IN " + purgeRunIDs + " AND status<>'PENDING'"},
		{"trading_normalization_staged_items", "run_id IN " + purgeRunIDs},
		{"trading_normalization_result_staging", "run_id IN " + purgeRunIDs},
		{"trading_normalization_audit", "run_id IN " + purgeRunIDs},
		{"trading_normalization_dispatches", "id IN " + purgeDispatchIDs + " AND run_id IN " + purgeRunIDs},
		{"trading_normalization_attempts", "run_id IN " + purgeRunIDs},
		{"trading_normalization_runs", "id IN " + purgeRunIDs + " AND trading_book_id IN " + bookIDs},
		{"trading_artifact_read_grants", "session_id IN " + CapturedSessionIDs + " AND artifact_id IN " + purgeArtifactIDs},
		{"trading_source_artifacts", "id IN " + purgeArtifactIDs + " AND import_session_id IN " + CapturedSessionIDs},
	}
	if hasNativeOrigins {
		rows = append(rows, primaryRelation{"trading_import_pin_origins", "session_id IN " + CapturedSessionIDs})
	}
	rows = append(rows,
		primaryRelation{"trading_import_sessions", "id IN " + CapturedSessionIDs + " AND trading_book_id IN " + bookIDs},
		primaryRelation{"trading_books", "id IN " + bookIDs},
	)

	return BookPrimaryRows{pool: pool, scope: scope, bookIDs: bookIDs, rows: rows}, nil
}

// Delete must run under the original deletion authority, after the caller
// has compared the captured identity sets against the live work.
func (r BookPrimaryRows) Delete(ctx context.Context, requestID int64) error {
	clearBooks := `UPDATE trading_books SET latest_ledger_revision_id=NULL,latest_analysis_run_id=NULL
WHERE id IN ` + r.bookIDs + ` AND num_nonnulls(latest_ledger_revision_id,latest_analysis_run_id) > 0`
	clearSessions := `UPDATE trading_import_sessions SET active_normalization_run_id=NULL,created_ledger_revision_id=NULL
WHERE id IN ` + CapturedSessionIDs + ` AND trading_book_id IN ` + r.bookIDs + `
  AND (active_normalization_run_id IS NOT NULL OR created_ledger_revision_id IS NOT NULL)`

	for _, query := range []string{insertSessionTombstones, clearBooks, clearSessions} {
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

func (r BookPrimaryRows) Absent(ctx context.Context, requestID int64) (bool, error) {
	var query strings.Builder
	query.WriteString(primaryAbsence(r.bookIDs))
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

const insertSessionTombstones = `
INSERT INTO trading_deleted_resources (owner_member_id,target_type,target_id,deletion_request_id)
SELECT r.owner_member_id,'TRADING_IMPORT_SESSION',t.session_id,r.id
FROM trading_deletion_requests r JOIN trading_deletion_session_tasks t ON t.request_id=r.id
WHERE r.id=$1
ON CONFLICT (owner_member_id,target_type,target_id) DO NOTHING`

func primaryAbsence(bookIDs string) string {
	return `
SELECT NOT EXISTS (
    SELECT 1 FROM trading_deletion_requests r JOIN trading_deletion_session_tasks t ON t.request_id=r.id
    WHERE r.id=$1 AND NOT EXISTS (
        SELECT 1 FROM trading_deleted_resources d WHERE d.owner_member_id=r.owner_member_id
            AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=t.session_id
    )
)
AND NOT EXISTS (SELECT 1 FROM trading_import_sessions WHERE trading_book_id IN ` + bookIDs + ` OR id IN ` + CapturedSessionIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE trading_book_id IN ` + bookIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_normalization_runs WHERE trading_book_id IN ` + bookIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_source_evidence_snapshots WHERE trading_book_id IN ` + bookIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates WHERE trading_book_id IN ` + bookIDs + `
    OR import_session_id IN ` + CapturedSessionIDs + `)`
}
