package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// CaptureReprocessing runs under the Workflow's Book Guard. The identity rows
// include every retained logical Run, regardless of state or visibility.
func (s *Store) CaptureReprocessing(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target) (bookdelete.BookInventory, error) {
	var count int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT count(*) FROM trading_reprocessing_run_identities
WHERE owner_member_id=$1::text::bigint AND trading_book_id=$2`,
		[]any{cmd.OwnerID, target.BookID}, &count)
	if err != nil {
		return bookdelete.BookInventory{}, unavailable(err)
	}

	return bookdelete.BookInventory{
		Count: count,
		Persist: func(ctx context.Context, receipt bookdelete.Receipt) error {
			if receipt.ID <= 0 || receipt.BookID != target.BookID || receipt.Generation <= 0 ||
				receipt.Generation-1 != target.Generation || receipt.Affected.ReprocessingRuns != count {
				return bookdelete.ErrIntegrity
			}

			var worksets, tasks int64
			err := s.scope.Scan(ctx, s.pool, insertReprocessingWorkset,
				[]any{receipt.ID, cmd.OwnerID, target.BookID, receipt.Generation, count}, &worksets, &tasks)
			if err != nil {
				return unavailable(err)
			}
			if worksets != 1 || tasks != count {
				return bookdelete.ErrIntegrity
			}

			return nil
		},
	}, nil
}

const insertReprocessingWorkset = `
WITH workset AS (
    INSERT INTO trading_reprocessing_book_deletion_worksets
        (request_id, owner_member_id, trading_book_id, deletion_generation, run_count)
    VALUES ($1, $2::text::bigint, $3, $4, $5)
    RETURNING request_id
), tasks AS (
    INSERT INTO trading_reprocessing_book_deletion_tasks (request_id, run_id)
    SELECT workset.request_id, runs.id FROM workset
    CROSS JOIN trading_reprocessing_run_identities runs
    WHERE runs.owner_member_id=$2::text::bigint AND runs.trading_book_id=$3
    RETURNING run_id
)
SELECT (SELECT count(*) FROM workset), (SELECT count(*) FROM tasks)`
