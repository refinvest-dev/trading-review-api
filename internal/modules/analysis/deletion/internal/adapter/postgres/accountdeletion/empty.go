package accountdeletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindEmpty(pool *pgxpool.Pool, scope *database.Scope) accountdelete.VerifyEmptyAnalysis {
	return Store{pool: pool, scope: scope}.verifyEmpty
}

func (s Store) verifyEmpty(ctx context.Context, lease accountdelete.Lease) error {
	var empty bool
	err := s.scope.Scan(ctx, s.pool, emptyAccountAnalysis,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID, lease.Generation}, &empty)
	if err != nil {
		return accountInventoryError(err)
	}
	if !empty {
		return accountdelete.ErrIntegrity
	}
	return nil
}

const emptyAccountAnalysis = `
SELECT EXISTS (SELECT 1 FROM trading_analysis_account_deletion_worksets
    WHERE request_id=$1 AND owner_member_id=$2 AND account_id=$3 AND deletion_generation=$4 AND run_count=0)
AND NOT EXISTS (SELECT 1 FROM trading_analysis_account_deletion_tasks WHERE request_id=$1)
AND NOT EXISTS (
    SELECT 1 FROM trading_analysis_run_identities n JOIN trading_account_deletion_book_scope b ON b.book_id=n.trading_book_id
    WHERE b.account_id=$3)
AND NOT EXISTS (
    SELECT 1 FROM trading_analysis_run_identities n
    JOIN trading_account_deletion_retained_book_scope b ON b.book_id=n.trading_book_id
    WHERE b.request_id=$1)`
