// Package sessiondeletion records and verifies Analysis inventory for an
// ImportSession deletion.
package sessiondeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func Bind(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return Store{pool: pool, scope: scope}.capture
}

// capture runs under the Workflow's Book lock. It counts the Runs of the
// Session's Revisions. An identity without a Run does not say which Revision it
// used, so it stops admission instead of being counted as zero.
func (s Store) capture(ctx context.Context, ownerID int64, target sessiondelete.Target) (sessiondelete.Inventory, error) {
	var unbound bool
	var count int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS(SELECT 1 FROM trading_analysis_run_identities n
        WHERE n.owner_member_id=$1 AND n.trading_book_id=$2
          AND NOT EXISTS (SELECT 1 FROM trading_analysis_runs r WHERE r.id=n.id)),
    (SELECT count(*) FROM trading_analysis_runs
        WHERE owner_member_id=$1 AND trading_book_id=$2 AND import_session_id=$3)`,
		[]any{ownerID, target.BookID, target.SessionID}, &unbound, &count)
	if err != nil {
		return sessiondelete.Inventory{}, inventoryError(err)
	}
	if unbound {
		return sessiondelete.Inventory{}, sessiondelete.ErrUnavailable
	}

	return sessiondelete.Inventory{
		Count: count,
		Persist: func(ctx context.Context, receipt sessiondelete.Receipt) error {
			if receipt.ID <= 0 || receipt.SessionID != target.SessionID || receipt.Generation-1 != target.Generation ||
				receipt.Affected.AnalysisRuns != count {
				return sessiondelete.ErrIntegrity
			}

			var saved, tasks int64
			err := s.scope.Scan(ctx, s.pool, insertSessionInventory,
				[]any{receipt.ID, ownerID, target.SessionID, receipt.Generation, count, target.BookID}, &saved, &tasks)
			if err != nil {
				return inventoryError(err)
			}
			if saved != 1 || tasks != count {
				return sessiondelete.ErrIntegrity
			}

			return nil
		},
	}, nil
}

const insertSessionInventory = `
WITH workset AS (
    INSERT INTO trading_analysis_session_deletion_worksets
        (request_id,owner_member_id,session_id,deletion_generation,run_count)
    VALUES ($1,$2,$3,$4,$5)
    RETURNING request_id
), tasks AS (
    INSERT INTO trading_analysis_session_deletion_tasks (request_id,run_id)
    SELECT (SELECT request_id FROM workset),id FROM trading_analysis_runs
    WHERE owner_member_id=$2 AND trading_book_id=$6 AND import_session_id=$3
    RETURNING run_id
)
SELECT (SELECT count(*) FROM workset),(SELECT count(*) FROM tasks)`

func inventoryError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return sessiondelete.ErrUnavailable
}

// Runs is what the Session deletion steps ask of Analysis. The lease carries the
// Session's Book; the Session itself is in the workset.
func Runs(pool *pgxpool.Pool, scope *database.Scope) bookdelete.AnalysisRuns {
	s := Store{pool: pool, scope: scope}
	return bookdelete.AnalysisRuns{
		NextRuntime: s.nextRuntime, RecordRuntime: s.recordRuntime,
		Removable: s.removable, Purge: s.purge, VerifyAbsent: s.verifyAbsent,
	}
}

func (s Store) nextRuntime(ctx context.Context, lease bookdelete.Lease) (*bookdelete.AnalysisRuntimeTarget, error) {
	if err := s.require(ctx, capturedSessionMatches, lease); err != nil {
		return nil, err
	}
	target, err := runcleanup.SessionTasks.NextRuntime(ctx, s.pool, s.scope, lease.RequestID)
	if err != nil {
		return nil, executionError(err)
	}

	return target, nil
}

func (s Store) recordRuntime(
	ctx context.Context, lease bookdelete.Lease, target bookdelete.AnalysisRuntimeTarget, at time.Time,
) error {
	if err := s.require(ctx, capturedSessionMatches, lease); err != nil {
		return err
	}
	recorded, err := runcleanup.SessionTasks.RecordRuntime(ctx, s.pool, s.scope, lease.RequestID, target.RunID, at)
	if err != nil {
		return executionError(err)
	}
	if !recorded {
		return bookdelete.ErrIntegrity
	}

	return nil
}

func (s Store) removable(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	if err := s.require(ctx, capturedSessionMatches, lease); err != nil {
		return false, err
	}
	removable, err := runcleanup.SessionTasks.Removable(ctx, s.pool, s.scope, lease.RequestID)
	if err != nil {
		return false, executionError(err)
	}

	return removable, nil
}

func (s Store) purge(ctx context.Context, lease bookdelete.Lease) error {
	removable, err := s.removable(ctx, lease)
	if err != nil {
		return err
	}
	if !removable {
		return bookdelete.ErrIntegrity
	}
	if err := runcleanup.SessionTasks.Purge(ctx, s.pool, s.scope, lease.RequestID); err != nil {
		return executionError(err)
	}

	return s.verifyAbsent(ctx, lease)
}

// verifyAbsent confirms that no Run of the Session is stored and that the Book has
// no identity that could belong to it. Runs of the other Sessions stay.
func (s Store) verifyAbsent(ctx context.Context, lease bookdelete.Lease) error {
	return s.require(ctx, absentSessionRuns, lease)
}

func (s Store) require(ctx context.Context, condition string, lease bookdelete.Lease) error {
	var holds bool
	err := s.scope.Scan(ctx, s.pool, condition,
		[]any{lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation}, &holds)
	if err != nil {
		return executionError(err)
	}
	if !holds {
		return bookdelete.ErrIntegrity
	}

	return nil
}

func executionError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return bookdelete.ErrUnavailable
}

// The original workset of the request, complete against its own count, and no
// identity on the Book whose Session is unknown.
const originalSessionWorkset = `
SELECT EXISTS (
    SELECT 1 FROM trading_analysis_session_deletion_worksets
    WHERE request_id=$1 AND owner_member_id=$2 AND deletion_generation=$4
      AND run_count=(SELECT count(*) FROM trading_analysis_session_deletion_tasks WHERE request_id=$1))
   AND NOT EXISTS (SELECT 1 FROM trading_analysis_run_identities n WHERE n.trading_book_id=$3
       AND NOT EXISTS (SELECT 1 FROM trading_analysis_runs r WHERE r.id=n.id))`

const sessionRuns = `
    SELECT 1 FROM trading_analysis_runs r
    JOIN trading_analysis_session_deletion_worksets w ON w.session_id=r.import_session_id
    WHERE w.request_id=$1 AND r.trading_book_id=$3`

const capturedSessionMatches = originalSessionWorkset + `
   AND NOT EXISTS (` + sessionRuns + `
       AND NOT EXISTS (SELECT 1 FROM trading_analysis_session_deletion_tasks t
           WHERE t.request_id=$1 AND t.run_id=r.id))`

var absentSessionRuns = originalSessionWorkset + `
   AND NOT EXISTS (` + sessionRuns + `)
   AND NOT ` + runcleanup.SessionTasks.Stored()
