package bookdeletion

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// Complete closes the retained original Book request with all six checkpoints.
// A false result means the raw storage checkpoints are still pending.
func (s *Store) Complete(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	if lease.Version == math.MaxInt64 {
		return false, bookdelete.ErrIntegrity
	}
	if err := s.lockRawStorage(ctx, lease); err != nil {
		return false, err
	}
	verified, err := s.verifyCompletionMaterial(ctx, lease.RequestID, lease.BookID)
	if err != nil || !verified {
		return false, err
	}

	updated, err := s.scope.Exec(ctx, s.pool, s.kind.complete, bookLeaseArguments(lease)...)
	if err != nil {
		return false, unavailable(err)
	}
	if updated != 1 {
		if _, err := s.rawStorageWindow(ctx, lease); err != nil {
			return false, err
		}
		return false, bookdelete.ErrIntegrity
	}

	return true, nil
}

func (s *Store) verifyCompletionMaterial(ctx context.Context, requestID, bookID int64) (bool, error) {
	raw, err := s.readRawStorageEvidence(ctx, requestID)
	if err != nil || !raw.recorded() {
		return false, err
	}

	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return false, err
	}
	if err := s.verifyPrimaryMaterialAbsent(ctx, requestID, rows); err != nil {
		return false, err
	}

	var reprocessingAbsent bool
	err = s.scope.Scan(ctx, s.pool, emptyReprocessingCoverage, []any{requestID, bookID}, &reprocessingAbsent)
	if err != nil {
		return false, unavailable(err)
	}
	if !reprocessingAbsent {
		return false, bookdelete.ErrIntegrity
	}
	return true, nil
}
