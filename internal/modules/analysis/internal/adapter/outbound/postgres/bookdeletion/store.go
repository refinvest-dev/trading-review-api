package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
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
