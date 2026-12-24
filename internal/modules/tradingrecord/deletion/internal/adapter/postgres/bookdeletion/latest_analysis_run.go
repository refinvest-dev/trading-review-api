package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// moveLatestAnalysisRun keeps the latest pointer of a Book that stays off the removed Runs (ADR-102, D14-7). A
// pointer to a captured Run takes the Run Analysis names for the Book's latest Revision, or null. A pointer to
// any other Run stays. After the removal was recorded, a pointer to a captured Run is an integrity failure.
func (s *Store) moveLatestAnalysisRun(ctx context.Context, lease bookdelete.Lease, recorded bool) error {
	if s.runs.Captured == nil || s.runs.LatestRun == nil {
		return bookdelete.ErrIntegrity
	}

	var current *int64
	var revision string
	err := s.scope.Scan(ctx, s.pool, `
SELECT latest_analysis_run_id,COALESCE(latest_ledger_revision_id::text,'') FROM trading_books
WHERE id=$1 AND owner_member_id=$2`, []any{lease.BookID, lease.OwnerID}, &current, &revision)
	// A replay may come after another request removed the Book.
	if errors.Is(err, pgx.ErrNoRows) && recorded {
		return nil
	}
	if err != nil {
		return unavailable(err)
	}
	if current == nil {
		return nil
	}

	captured, err := s.runs.Captured(ctx, lease, *current)
	if err != nil || !captured {
		return err
	}
	if recorded {
		return bookdelete.ErrIntegrity
	}

	var next *int64
	if revision != "" {
		if next, err = s.runs.LatestRun(ctx, lease, revision); err != nil {
			return err
		}
	}
	moved, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_books SET latest_analysis_run_id=$2,version=version+1,
    updated_at=GREATEST(updated_at,statement_timestamp())
WHERE id=$1 AND latest_analysis_run_id=$3`, lease.BookID, next, *current)
	if err != nil {
		return unavailable(err)
	}
	if moved != 1 {
		return bookdelete.ErrIntegrity
	}

	return nil
}
