package sessiondeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
)

// CaptureReprocessing runs under the Workflow's Book lock. The identities do not
// say which Revision a Run used, so any identity on the Book stops admission
// instead of being counted as zero.
func (s *Store) CaptureReprocessing(ctx context.Context, ownerID int64, target sessiondelete.Target) (sessiondelete.Inventory, error) {
	var present bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS(SELECT 1 FROM trading_reprocessing_run_identities
    WHERE owner_member_id=$1 AND trading_book_id=$2)`, []any{ownerID, target.BookID}, &present)
	if err != nil {
		return sessiondelete.Inventory{}, storageError(err)
	}
	if present {
		return sessiondelete.Inventory{}, sessiondelete.ErrUnavailable
	}

	return sessiondelete.Inventory{
		Persist: func(ctx context.Context, receipt sessiondelete.Receipt) error {
			if receipt.ID <= 0 || receipt.SessionID != target.SessionID || receipt.Generation-1 != target.Generation ||
				receipt.Affected.ReprocessingRuns != 0 {
				return sessiondelete.ErrIntegrity
			}

			_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_reprocessing_session_deletion_worksets
    (request_id,owner_member_id,session_id,deletion_generation,run_count)
VALUES ($1,$2,$3,$4,0)`, receipt.ID, ownerID, target.SessionID, receipt.Generation)

			return storageError(err)
		},
	}, nil
}
