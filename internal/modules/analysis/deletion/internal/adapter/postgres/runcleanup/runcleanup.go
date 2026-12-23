// Package runcleanup removes the Analysis Runs one deletion request captured. The caller holds the deletion
// locks of the scope and has checked that the captured set still matches it.
package runcleanup

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Tasks is the task table of one deletion kind.
type Tasks string

const (
	BookTasks    Tasks = "trading_analysis_book_deletion_tasks"
	SessionTasks Tasks = "trading_analysis_session_deletion_tasks"
	AccountTasks Tasks = "trading_analysis_account_deletion_tasks"
)

// Removable reports whether every captured Run still stored is only database rows. That holds for a Run that was
// admitted and never dispatched. A Run that moved on, or an identity without a Run, may have left a Compute job,
// input files or a result behind, and nothing here can prove those absent. Binding input files raises a Run's
// version, so such a Run stays held until deletion also removes bindings and files.
func (t Tasks) Removable(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64) (bool, error) {
	var removable bool
	err := scope.Scan(ctx, pool, `
SELECT NOT EXISTS (
    SELECT 1 FROM `+string(t)+` t
    JOIN trading_analysis_run_identities n ON n.id=t.run_id
    LEFT JOIN trading_analysis_runs r ON r.id=n.id
    LEFT JOIN trading_analysis_dispatches d ON d.run_id=n.id
    WHERE t.request_id=$1 AND (r.status IS DISTINCT FROM 'PENDING' OR r.progress_stage IS DISTINCT FROM 'QUEUED'
        OR r.version IS DISTINCT FROM 0 OR d.status IS DISTINCT FROM 'PENDING'))`,
		[]any{requestID}, &removable)

	return removable, err
}

// Purge retires the request keys and removes the Dispatches, Runs and identities of the captured Runs. A Run that
// a sibling request already removed is left as it is.
func (t Tasks) Purge(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64) error {
	captured := `IN (SELECT run_id FROM ` + string(t) + ` WHERE request_id=$1)`

	for _, statement := range []string{
		`UPDATE trading_analysis_run_keys SET run_id=NULL,deletion_request_id=$1 WHERE run_id ` + captured,
		`DELETE FROM trading_analysis_dispatches WHERE run_id ` + captured,
		`DELETE FROM trading_analysis_runs WHERE id ` + captured,
		`DELETE FROM trading_analysis_run_identities WHERE id ` + captured,
	} {
		if _, err := scope.Exec(ctx, pool, statement, requestID); err != nil {
			return err
		}
	}

	return nil
}

// Stored is the condition that a captured Run of the request is still stored. $1 is the request ID.
func (t Tasks) Stored() string {
	return `EXISTS (SELECT 1 FROM ` + string(t) + ` t WHERE t.request_id=$1
    AND (EXISTS (SELECT 1 FROM trading_analysis_run_identities n WHERE n.id=t.run_id)
        OR EXISTS (SELECT 1 FROM trading_analysis_runs r WHERE r.id=t.run_id)))`
}
