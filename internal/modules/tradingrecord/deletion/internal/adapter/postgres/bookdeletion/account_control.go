package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func (s *Store) checkExecutionParent(ctx context.Context, locks bookscope.Locks, parent accountstate.Snapshot, lease bookdelete.Lease) error {
	if parent.Status == lifecycle.Active || parent.Status == lifecycle.Archived {
		err := locks.CheckAccountTombstone(ctx, parent.Owner, parent.ID)
		if errors.Is(err, bookscope.ErrTombstoned) {
			return bookdelete.ErrExecutionControl
		}
		if err != nil {
			return unavailable(err)
		}

		return nil
	}

	// An Account block permits only the originally delegated independent Book
	// request. The Account generation is checked against its own root.
	var parentRequest int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT a.id FROM trading_deleted_resources t
JOIN trading_deletion_requests a ON a.id=t.deletion_request_id
JOIN trading_deletion_worksets w ON w.request_id=a.id AND w.captured_at=a.requested_at
WHERE t.owner_member_id=$1 AND t.target_type='TRADING_ACCOUNT' AND t.target_id=$2
    AND a.owner_member_id=t.owner_member_id AND a.target_type=t.target_type AND a.target_id=t.target_id
    AND a.requested_scope='ACCOUNT_SUBTREE' AND a.deletion_generation=$3 AND a.remediation_of IS NULL
    AND a.state IN ('REQUESTED','CANCELLING_JOBS','PURGING_PRIMARY','PURGING_OBJECTS','FAILED')`,
		[]any{lease.OwnerID, lease.AccountID, parent.DeletionGeneration}, &parentRequest)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ErrExecutionControl
	}
	if err != nil {
		return unavailable(err)
	}

	var linked bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT EXISTS(SELECT 1 FROM trading_account_deletion_books b
WHERE b.request_id=$1 AND b.book_id=$2 AND b.book_generation=$3 AND b.independent_request_id=$4
    AND b.live_at_admission AND NOT b.requires_recovery)`,
		[]any{parentRequest, lease.BookID, lease.Generation, lease.RequestID}, &linked)
	if err != nil {
		return unavailable(err)
	}
	if !linked {
		return bookdelete.ErrExecutionControl
	}

	return nil
}
