package accountdeletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindReprocessing(pool *pgxpool.Pool, scope *database.Scope) accountdelete.CaptureInventory {
	return Store{pool: pool, scope: scope}.captureReprocessing
}

func (s Store) captureReprocessing(ctx context.Context, ownerID int64, target accountdelete.Target) (accountdelete.Inventory, error) {
	var count int64
	err := s.scope.Scan(ctx, s.pool, "SELECT count(*) "+reprocessingScope, []any{ownerID, target.ID}, &count)
	if err != nil {
		return accountdelete.Inventory{}, unavailable(err)
	}

	return accountdelete.Inventory{
		Count: count,
		Persist: func(ctx context.Context, r accountdelete.Receipt) error {
			if r.ID <= 0 || r.AccountID != target.ID || r.Generation-1 != target.Generation || r.Affected.ReprocessingRuns != count {
				return accountdelete.ErrIntegrity
			}

			var saved, tasks int64
			err := s.scope.Scan(ctx, s.pool, insertReprocessing,
				[]any{ownerID, target.ID, r.ID, r.Generation, count}, &saved, &tasks)
			if err != nil {
				return unavailable(err)
			}
			if saved != 1 || tasks != count {
				return accountdelete.ErrIntegrity
			}

			return nil
		},
	}, nil
}

const reprocessingScope = `
FROM trading_reprocessing_run_identities r JOIN trading_books b
    ON b.id=r.trading_book_id AND b.owner_member_id=r.owner_member_id
WHERE b.owner_member_id=$1 AND b.account_id=$2`

const insertReprocessing = `
WITH workset AS (
    INSERT INTO trading_reprocessing_account_deletion_worksets
        (request_id,owner_member_id,account_id,deletion_generation,run_count)
    VALUES ($3,$1,$2,$4,$5)
    RETURNING request_id
), tasks AS (
    INSERT INTO trading_reprocessing_account_deletion_tasks (request_id,run_id,book_id)
    SELECT (SELECT request_id FROM workset),r.id,r.trading_book_id ` + reprocessingScope + `
    RETURNING run_id
)
SELECT (SELECT count(*) FROM workset),(SELECT count(*) FROM tasks)`
