package accountdeletion

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindEmpty confirms that no captured Run is stored and that the Account's Books
// have no late identity.
func BindEmpty(pool *pgxpool.Pool, scope *database.Scope) accountdelete.VerifyEmptyAnalysis {
	return Store{pool: pool, scope: scope}.verifyEmpty
}

// BindRuns is what the Account deletion steps ask of Analysis before the Runs are absent.
func BindRuns(pool *pgxpool.Pool, scope *database.Scope) accountdelete.AnalysisRuns {
	s := Store{pool: pool, scope: scope}
	return accountdelete.AnalysisRuns{
		NextRuntime: s.nextRuntime, RecordRuntime: s.recordRuntime, Removable: s.removable, Purge: s.purge,
	}
}

func (s Store) nextRuntime(ctx context.Context, lease accountdelete.Lease) (*bookdelete.AnalysisRuntimeTarget, error) {
	if err := s.require(ctx, capturedAccountMatches, lease); err != nil {
		return nil, err
	}
	target, err := runcleanup.AccountTasks.NextRuntime(ctx, s.pool, s.scope, lease.RequestID)
	if err != nil {
		return nil, accountInventoryError(err)
	}

	return target, nil
}

func (s Store) recordRuntime(
	ctx context.Context, lease accountdelete.Lease, target bookdelete.AnalysisRuntimeTarget, at time.Time,
) error {
	if err := s.require(ctx, capturedAccountMatches, lease); err != nil {
		return err
	}
	recorded, err := runcleanup.AccountTasks.RecordRuntime(ctx, s.pool, s.scope, lease.RequestID, target.RunID, at)
	if err != nil {
		return accountInventoryError(err)
	}
	if !recorded {
		return accountdelete.ErrIntegrity
	}

	return nil
}

func (s Store) removable(ctx context.Context, lease accountdelete.Lease) (bool, error) {
	if err := s.require(ctx, capturedAccountMatches, lease); err != nil {
		return false, err
	}
	removable, err := runcleanup.AccountTasks.Removable(ctx, s.pool, s.scope, lease.RequestID)
	if err != nil {
		return false, accountInventoryError(err)
	}

	return removable, nil
}

// purge also covers the Runs of independently deleted Books. Their own requests
// removed them before this one reaches its primary purge.
func (s Store) purge(ctx context.Context, lease accountdelete.Lease) error {
	removable, err := s.removable(ctx, lease)
	if err != nil {
		return err
	}
	if !removable {
		return accountdelete.ErrIntegrity
	}
	if err := runcleanup.AccountTasks.Purge(ctx, s.pool, s.scope, lease.RequestID); err != nil {
		return accountInventoryError(err)
	}

	return s.verifyEmpty(ctx, lease)
}

func (s Store) verifyEmpty(ctx context.Context, lease accountdelete.Lease) error {
	return s.require(ctx, emptyAccountAnalysis, lease)
}

func (s Store) require(ctx context.Context, condition string, lease accountdelete.Lease) error {
	var holds bool
	err := s.scope.Scan(ctx, s.pool, condition,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID, lease.Generation}, &holds)
	if err != nil {
		return accountInventoryError(err)
	}
	if !holds {
		return accountdelete.ErrIntegrity
	}

	return nil
}

// The original workset of the request, complete against its own count.
const originalAccountWorkset = `
SELECT EXISTS (SELECT 1 FROM trading_analysis_account_deletion_worksets
    WHERE request_id=$1 AND owner_member_id=$2 AND account_id=$3 AND deletion_generation=$4
      AND run_count=(SELECT count(*) FROM trading_analysis_account_deletion_tasks WHERE request_id=$1))`

const capturedAccountMatches = originalAccountWorkset + `
AND NOT EXISTS (
    SELECT 1 FROM trading_analysis_run_identities n JOIN trading_account_deletion_book_scope b ON b.book_id=n.trading_book_id
    WHERE b.account_id=$3
      AND NOT EXISTS (SELECT 1 FROM trading_analysis_account_deletion_tasks t WHERE t.request_id=$1 AND t.run_id=n.id))`

var emptyAccountAnalysis = originalAccountWorkset + `
AND NOT EXISTS (
    SELECT 1 FROM trading_analysis_run_identities n JOIN trading_account_deletion_book_scope b ON b.book_id=n.trading_book_id
    WHERE b.account_id=$3)
AND NOT EXISTS (
    SELECT 1 FROM trading_analysis_run_identities n
    JOIN trading_account_deletion_retained_book_scope b ON b.book_id=n.trading_book_id
    WHERE b.request_id=$1)
AND NOT ` + runcleanup.AccountTasks.Stored()
