package bookdeletion

import (
	"context"
	"slices"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const (
	purgeBookID      = `(SELECT target_id FROM trading_deletion_requests WHERE id=$1)`
	purgeSessionIDs  = `(SELECT session_id FROM trading_deletion_session_tasks WHERE request_id=$1)`
	purgeArtifactIDs = `(SELECT artifact_id FROM trading_deletion_object_tasks WHERE request_id=$1)`
	purgeRevisionIDs = `(SELECT revision_id FROM trading_deletion_revision_tasks WHERE request_id=$1)`
	purgeRunIDs      = `(SELECT run_id FROM trading_deletion_runtime_tasks WHERE request_id=$1)`
	purgeDispatchIDs = `(SELECT dispatch_id FROM trading_deletion_dispatch_tasks WHERE request_id=$1)`
)

// All identifiers here are static schema names. Predicates are shared by the
// deletes and the final absence query so each removed relation has a proof.
type primaryPurgeRows struct {
	table string
	where string
}

func (s *Store) primaryPurgeRelations(ctx context.Context) ([]primaryPurgeRows, error) {
	var hasNativeOrigins bool
	err := s.scope.Scan(ctx, s.pool, `SELECT to_regclass('trading_import_pin_origins') IS NOT NULL`, nil, &hasNativeOrigins)
	if err != nil {
		return nil, unavailable(err)
	}

	rows := []primaryPurgeRows{
		{"trading_ledger_analytics_supplement", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_allocations", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_revision_records", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_review_units", "revision_id IN " + purgeRevisionIDs},
		{"trading_ledger_revisions", "id IN " + purgeRevisionIDs + " AND trading_book_id=" + purgeBookID},
		{"trading_records", "trading_book_id=" + purgeBookID},
		{"trading_source_evidence_snapshots", "trading_book_id=" + purgeBookID +
			" AND import_session_id IN " + purgeSessionIDs + " AND source_artifact_id IN " + purgeArtifactIDs},
		{"trading_normalization_ack_dispatches", "run_id IN " + purgeRunIDs + " AND status<>'PENDING'"},
		{"trading_normalization_staged_items", "run_id IN " + purgeRunIDs},
		{"trading_normalization_result_staging", "run_id IN " + purgeRunIDs},
		{"trading_normalization_audit", "run_id IN " + purgeRunIDs},
		{"trading_normalization_dispatches", "id IN " + purgeDispatchIDs + " AND run_id IN " + purgeRunIDs},
		{"trading_normalization_attempts", "run_id IN " + purgeRunIDs},
		{"trading_normalization_runs", "id IN " + purgeRunIDs + " AND trading_book_id=" + purgeBookID},
		{"trading_artifact_read_grants", "session_id IN " + purgeSessionIDs + " AND artifact_id IN " + purgeArtifactIDs},
		{"trading_source_artifacts", "id IN " + purgeArtifactIDs + " AND import_session_id IN " + purgeSessionIDs},
	}
	if hasNativeOrigins {
		rows = append(rows, primaryPurgeRows{"trading_import_pin_origins", "session_id IN " + purgeSessionIDs})
	}
	rows = append(rows,
		primaryPurgeRows{"trading_import_sessions", "id IN " + purgeSessionIDs + " AND trading_book_id=" + purgeBookID},
		primaryPurgeRows{"trading_books", "id=" + purgeBookID},
	)

	return rows, nil
}

func (s *Store) purgePrimaryRows(ctx context.Context, requestID int64, recorded bool) error {
	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return err
	}
	if !recorded {
		if err := s.deletePrimaryRows(ctx, requestID, rows); err != nil {
			return err
		}
	}

	return s.verifyPrimaryMaterialAbsent(ctx, requestID, rows)
}

func (s *Store) verifyPrimaryMaterialAbsent(ctx context.Context, requestID int64, rows []primaryPurgeRows) error {
	// A retained ACK envelope is control data. Its dispatcher can mark it
	// acknowledged while the deletion is in progress.
	rows = slices.DeleteFunc(rows, func(row primaryPurgeRows) bool {
		return row.table == "trading_normalization_ack_dispatches"
	})
	return s.verifyPrimaryRowsAbsent(ctx, requestID, rows)
}

func (s *Store) deletePrimaryRows(ctx context.Context, requestID int64, rows []primaryPurgeRows) error {
	for _, query := range []string{insertSessionTombstones, clearPrimaryBookPointer, clearPrimarySessionPointers} {
		if _, err := s.scope.Exec(ctx, s.pool, query, requestID); err != nil {
			return unavailable(err)
		}
	}
	for _, row := range rows {
		if _, err := s.scope.Exec(ctx, s.pool, "DELETE FROM "+row.table+" WHERE "+row.where, requestID); err != nil {
			return unavailable(err)
		}
	}

	return nil
}

func (s *Store) verifyPrimaryRowsAbsent(ctx context.Context, requestID int64, rows []primaryPurgeRows) error {
	var query strings.Builder
	query.WriteString(verifyPrimaryControl)
	for _, row := range rows {
		query.WriteString(" AND NOT EXISTS (SELECT 1 FROM " + row.table + " WHERE " + row.where + ")")
	}

	var absent bool
	if err := s.scope.Scan(ctx, s.pool, query.String(), []any{requestID}, &absent); err != nil {
		return unavailable(err)
	}
	if !absent {
		return bookdelete.ErrIntegrity
	}

	return nil
}

const insertSessionTombstones = `
INSERT INTO trading_deleted_resources (owner_member_id,target_type,target_id,deletion_request_id)
SELECT r.owner_member_id,'TRADING_IMPORT_SESSION',t.session_id,r.id
FROM trading_deletion_requests r JOIN trading_deletion_session_tasks t ON t.request_id=r.id
WHERE r.id=$1
ON CONFLICT (owner_member_id,target_type,target_id) DO NOTHING`

const clearPrimaryBookPointer = `
UPDATE trading_books SET latest_ledger_revision_id=NULL WHERE id=` + purgeBookID + ` AND latest_ledger_revision_id IS NOT NULL`

const clearPrimarySessionPointers = `
UPDATE trading_import_sessions SET active_normalization_run_id=NULL,created_ledger_revision_id=NULL
WHERE id IN ` + purgeSessionIDs + ` AND trading_book_id=` + purgeBookID + `
  AND (active_normalization_run_id IS NOT NULL OR created_ledger_revision_id IS NOT NULL)`

const verifyPrimaryControl = `
SELECT NOT EXISTS (
    SELECT 1 FROM trading_deletion_requests r JOIN trading_deletion_session_tasks t ON t.request_id=r.id
    WHERE r.id=$1 AND NOT EXISTS (
        SELECT 1 FROM trading_deleted_resources d WHERE d.owner_member_id=r.owner_member_id
            AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=t.session_id
    )
)
AND NOT EXISTS (SELECT 1 FROM trading_import_sessions WHERE trading_book_id=` + purgeBookID + ` OR id IN ` + purgeSessionIDs + `)
AND NOT EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE trading_book_id=` + purgeBookID + `)
AND NOT EXISTS (SELECT 1 FROM trading_normalization_runs WHERE trading_book_id=` + purgeBookID + `)
AND NOT EXISTS (SELECT 1 FROM trading_source_evidence_snapshots WHERE trading_book_id=` + purgeBookID + `)
AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates WHERE trading_book_id=` + purgeBookID + `
    OR import_session_id IN ` + purgeSessionIDs + `)`
