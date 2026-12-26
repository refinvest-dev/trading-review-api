// Package runcleanup removes the Analysis Runs one deletion request captured. The caller holds the deletion
// locks of the scope and has checked that the captured set still matches it.
package runcleanup

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Tasks is the task table of one deletion kind.
type Tasks string

const (
	BookTasks    Tasks = "trading_analysis_book_deletion_tasks"
	SessionTasks Tasks = "trading_analysis_session_deletion_tasks"
	AccountTasks Tasks = "trading_analysis_account_deletion_tasks"
)

// A Run may be on Compute from the commit of its send fence on. A job ID says the same.
const sent = `(d.create_started_at IS NOT NULL OR d.job_id IS NOT NULL)`

// Removable reports whether every captured Run still stored may be removed. A Run that was never sent is only
// database rows and input files: Go's own record is the proof that Compute has nothing (ADR-105 C2). A sent Run,
// completed or not, waits until this request has confirmed it absent. Any other state, such as a completed Run
// that was never sent or an identity without a Run, stays held.
func (t Tasks) Removable(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64) (bool, error) {
	var removable bool
	err := scope.Scan(ctx, pool, `
SELECT NOT EXISTS (
    SELECT 1 FROM `+string(t)+` t
    JOIN trading_analysis_run_identities n ON n.id=t.run_id
    LEFT JOIN trading_analysis_runs r ON r.id=n.id
    LEFT JOIN trading_analysis_dispatches d ON d.run_id=n.id
    WHERE t.request_id=$1 AND NOT COALESCE(
        CASE WHEN `+sent+`
            THEN t.runtime_verified_at IS NOT NULL AND r.status IN ('PENDING','RUNNING','COMPLETED','FAILED')
            ELSE (r.status='PENDING' AND d.status IN ('PENDING','SUBMIT_READY','OBSOLETE'))
                OR (r.status='FAILED' AND d.status='TERMINAL_FAILURE')
        END, false))`,
		[]any{requestID}, &removable)

	return removable, err
}

// NextRuntime returns the captured Run that Compute may hold and that this request has not confirmed absent, or
// nil. It takes the Run asked longest ago, so that one that stays pending does not keep the others waiting.
func (t Tasks) NextRuntime(
	ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64,
) (*bookdelete.AnalysisRuntimeTarget, error) {
	var target bookdelete.AnalysisRuntimeTarget
	err := scope.Scan(ctx, pool, `
WITH next AS (
    SELECT c.run_id, r.ledger_revision_id::text AS revision_id
    FROM `+string(t)+` c
    JOIN trading_analysis_runs r ON r.id=c.run_id
    JOIN trading_analysis_dispatches d ON d.run_id=c.run_id
    WHERE c.request_id=$1 AND c.runtime_verified_at IS NULL AND `+sent+`
    ORDER BY c.runtime_checked_at NULLS FIRST, c.run_id
    LIMIT 1
)
UPDATE `+string(t)+` t SET runtime_checked_at=clock_timestamp()
FROM next WHERE t.request_id=$1 AND t.run_id=next.run_id
RETURNING next.run_id, next.revision_id`,
		[]any{requestID}, &target.RunID, &target.RevisionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &target, nil
}

// RecordRuntime stores that the captured Run was confirmed absent. It reports false when the request holds no
// such unconfirmed Run.
func (t Tasks) RecordRuntime(
	ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID, runID int64, at time.Time,
) (bool, error) {
	count, err := scope.Exec(ctx, pool, `
UPDATE `+string(t)+` SET runtime_verified_at=$3
WHERE request_id=$1 AND run_id=$2 AND runtime_verified_at IS NULL`, requestID, runID, at)

	return count == 1, err
}

// resultTables hold what is stored of a result and its acknowledgement, each row under its Run ID. The rows that
// refer to the result header come before it. The delete and the absence proof read the same list.
var resultTables = []string{
	"trading_analysis_result_chunks",
	"trading_analysis_result_metrics",
	"trading_analysis_result_memberships",
	"trading_analysis_result_units",
	"trading_analysis_result_pairs",
	"trading_analysis_results",
	"trading_analysis_result_acks",
}

// Purge retires the request keys and removes the results, acknowledgements, grants, bindings, input file rows,
// Dispatches, Runs and identities of the captured Runs. The files themselves were removed with the temporary
// copies. A Run that a sibling request already removed is left as it is.
func (t Tasks) Purge(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, requestID int64) error {
	captured := `IN (SELECT run_id FROM ` + string(t) + ` WHERE request_id=$1)`

	statements := []string{
		`UPDATE trading_analysis_run_keys SET run_id=NULL,deletion_request_id=$1 WHERE run_id ` + captured,
	}
	for _, table := range resultTables {
		statements = append(statements, `DELETE FROM `+table+` WHERE run_id `+captured)
	}
	statements = append(statements,
		`DELETE FROM trading_analysis_input_grants WHERE run_id `+captured,
		`DELETE FROM trading_analysis_input_bindings WHERE run_id `+captured,
		// The rows of one Revision go with its first Run: every Run of the Revision is in the same deletion scope.
		`DELETE FROM trading_analysis_input_files WHERE revision_id IN
    (SELECT ledger_revision_id FROM trading_analysis_runs WHERE id `+captured+`)`,
		`DELETE FROM trading_analysis_dispatches WHERE run_id `+captured,
		`DELETE FROM trading_analysis_runs WHERE id `+captured,
		`DELETE FROM trading_analysis_run_identities WHERE id `+captured,
	)

	for _, statement := range statements {
		if _, err := scope.Exec(ctx, pool, statement, requestID); err != nil {
			return err
		}
	}

	return nil
}

// Stored is the condition that something of a captured Run of the request is still stored. $1 is the request ID.
func (t Tasks) Stored() string {
	var condition strings.Builder
	condition.WriteString(`EXISTS (SELECT 1 FROM ` + string(t) + ` t WHERE t.request_id=$1
    AND (EXISTS (SELECT 1 FROM trading_analysis_run_identities n WHERE n.id=t.run_id)
        OR EXISTS (SELECT 1 FROM trading_analysis_runs r WHERE r.id=t.run_id)`)
	for _, table := range resultTables {
		condition.WriteString(`
        OR EXISTS (SELECT 1 FROM ` + table + ` x WHERE x.run_id=t.run_id)`)
	}
	condition.WriteString(`))`)

	return condition.String()
}
