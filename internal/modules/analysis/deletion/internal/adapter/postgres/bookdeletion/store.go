package bookdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store {
	return &Store{pool: pool, scope: scope}
}

// Capture runs under the Workflow's Book Guard. The identity rows
// include every retained logical Run, regardless of state or visibility.
func (s *Store) Capture(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target) (bookdelete.BookInventory, error) {
	var count int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT count(*) FROM trading_analysis_run_identities
WHERE owner_member_id=$1::text::bigint AND trading_book_id=$2`,
		[]any{cmd.OwnerID, target.BookID}, &count)
	if err != nil {
		return bookdelete.BookInventory{}, inventoryError(err)
	}

	return bookdelete.BookInventory{
		Count: count,
		Persist: func(ctx context.Context, receipt bookdelete.Receipt) error {
			if receipt.ID <= 0 || receipt.BookID != target.BookID || receipt.Generation <= 0 ||
				receipt.Generation-1 != target.Generation || receipt.Affected.AnalysisRuns != count {
				return bookdelete.ErrIntegrity
			}

			var worksets, tasks int64
			err := s.scope.Scan(ctx, s.pool, insertAnalysisWorkset,
				[]any{receipt.ID, cmd.OwnerID, target.BookID, receipt.Generation, count}, &worksets, &tasks)
			if err != nil {
				return inventoryError(err)
			}
			if worksets != 1 || tasks != count {
				return bookdelete.ErrIntegrity
			}

			return nil
		},
	}, nil
}

// Runs is what the Book deletion steps ask of Analysis.
func (s *Store) Runs() bookdelete.AnalysisRuns {
	return bookdelete.AnalysisRuns{
		NextRuntime: s.nextRuntime, RecordRuntime: s.recordRuntime,
		Removable: s.removable, Purge: s.purge, VerifyAbsent: s.VerifyAbsent,
	}
}

func (s *Store) nextRuntime(ctx context.Context, lease bookdelete.Lease) (*bookdelete.AnalysisRuntimeTarget, error) {
	if err := s.require(ctx, capturedBookMatches, lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation); err != nil {
		return nil, err
	}
	target, err := runcleanup.BookTasks.NextRuntime(ctx, s.pool, s.scope, lease.RequestID)
	if err != nil {
		return nil, inventoryError(err)
	}

	return target, nil
}

func (s *Store) recordRuntime(
	ctx context.Context, lease bookdelete.Lease, target bookdelete.AnalysisRuntimeTarget, at time.Time,
) error {
	if err := s.require(ctx, capturedBookMatches, lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation); err != nil {
		return err
	}
	recorded, err := runcleanup.BookTasks.RecordRuntime(ctx, s.pool, s.scope, lease.RequestID, target.RunID, at)
	if err != nil {
		return inventoryError(err)
	}
	if !recorded {
		return bookdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) removable(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	if err := s.require(ctx, capturedBookMatches, lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation); err != nil {
		return false, err
	}
	removable, err := runcleanup.BookTasks.Removable(ctx, s.pool, s.scope, lease.RequestID)
	if err != nil {
		return false, inventoryError(err)
	}

	return removable, nil
}

func (s *Store) purge(ctx context.Context, lease bookdelete.Lease) error {
	removable, err := s.removable(ctx, lease)
	if err != nil {
		return err
	}
	if !removable {
		return bookdelete.ErrIntegrity
	}
	if err := runcleanup.BookTasks.Purge(ctx, s.pool, s.scope, lease.RequestID); err != nil {
		return inventoryError(err)
	}

	return s.VerifyAbsent(ctx, lease)
}

// VerifyAbsent confirms that no captured Run is stored and that the Book has no
// late identity.
func (s *Store) VerifyAbsent(ctx context.Context, lease bookdelete.Lease) error {
	return s.require(ctx, absentBookRuns, lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation)
}

func (s *Store) VerifyCompletedBook(ctx context.Context, ref bookdelete.CompletedBook) error {
	return s.require(ctx, absentBookRuns, ref.RequestID, ref.OwnerID, ref.BookID, ref.Generation)
}

func (s *Store) require(ctx context.Context, condition string, requestID, ownerID, bookID, generation int64) error {
	var holds bool
	err := s.scope.Scan(ctx, s.pool, condition, []any{requestID, ownerID, bookID, generation}, &holds)
	if err != nil {
		return inventoryError(err)
	}
	if !holds {
		return bookdelete.ErrIntegrity
	}

	return nil
}

// The original workset of the request, complete against its own count.
const originalBookWorkset = `
SELECT EXISTS (
    SELECT 1 FROM trading_analysis_book_deletion_worksets
    WHERE request_id=$1 AND owner_member_id=$2 AND trading_book_id=$3 AND deletion_generation=$4
      AND run_count=(SELECT count(*) FROM trading_analysis_book_deletion_tasks WHERE request_id=$1))`

const capturedBookMatches = originalBookWorkset + `
   AND NOT EXISTS (SELECT 1 FROM trading_analysis_run_identities n WHERE n.trading_book_id=$3
       AND NOT EXISTS (SELECT 1 FROM trading_analysis_book_deletion_tasks t
           WHERE t.request_id=$1 AND t.run_id=n.id))`

var absentBookRuns = originalBookWorkset + `
   AND NOT EXISTS (SELECT 1 FROM trading_analysis_run_identities WHERE trading_book_id=$3)
   AND NOT ` + runcleanup.BookTasks.Stored()

const insertAnalysisWorkset = `
WITH workset AS (
    INSERT INTO trading_analysis_book_deletion_worksets
        (request_id, owner_member_id, trading_book_id, deletion_generation, run_count)
    VALUES ($1, $2::text::bigint, $3, $4, $5)
    RETURNING request_id
), tasks AS (
    INSERT INTO trading_analysis_book_deletion_tasks (request_id, run_id)
    SELECT workset.request_id, runs.id FROM workset
    CROSS JOIN trading_analysis_run_identities runs
    WHERE runs.owner_member_id=$2::text::bigint AND runs.trading_book_id=$3
    RETURNING run_id
)
SELECT (SELECT count(*) FROM workset), (SELECT count(*) FROM tasks)`

func inventoryError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return bookdelete.ErrUnavailable
	}
}
