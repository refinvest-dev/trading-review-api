package accountdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

func (s Store) plan(ctx context.Context, offered accountdelete.Lease, afterBookID int64, limit int) (accountdelete.Plan, error) {
	if offered.Phase != accountdelete.PhaseRequested && offered.Phase != accountdelete.PhaseCancellingJobs {
		return accountdelete.Plan{}, accountdelete.ErrInvalidArgument
	}
	lease, err := s.lockLease(ctx, offered)
	if err != nil {
		return accountdelete.Plan{}, err
	}
	if !matchPlanLease(offered, lease) {
		return accountdelete.Plan{}, accountdelete.ErrLeaseLost
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return accountdelete.Plan{}, err
	}

	if lease.Phase == accountdelete.PhaseRequested {
		lease, err = s.beginAccountCancellation(ctx, lease)
		if err != nil {
			return accountdelete.Plan{}, err
		}
	}

	var unbound bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT EXISTS(SELECT 1 FROM trading_account_deletion_unresolved_books WHERE request_id=$1)`,
		[]any{lease.RequestID}, &unbound)
	if err != nil {
		return accountdelete.Plan{}, unavailable(err)
	}
	books, err := s.loadBooks(ctx, lease, afterBookID, limit+1)
	if err != nil {
		return accountdelete.Plan{}, err
	}
	until, err := s.executionWindow(ctx, lease)
	if err != nil {
		return accountdelete.Plan{}, err
	}

	hasMore := len(books) > limit
	if hasMore {
		books = books[:limit:limit]
	}
	return accountdelete.Plan{
		Lease: lease, ExecuteBefore: until, Books: books, HasMore: hasMore, HasUnboundBooks: unbound,
	}, nil
}

func matchPlanLease(offered, current accountdelete.Lease) bool {
	if offered.Version == current.Version && offered.Phase == current.Phase {
		return true
	}
	// Retry the first Plan after an unknown commit under the original token.
	return offered.Phase == accountdelete.PhaseRequested && current.Phase == accountdelete.PhaseCancellingJobs &&
		offered.Version < math.MaxInt64 && current.Version == offered.Version+1
}

func (s Store) beginAccountCancellation(ctx context.Context, lease accountdelete.Lease) (accountdelete.Lease, error) {
	if lease.Version == math.MaxInt64 {
		return accountdelete.Lease{}, accountdelete.ErrIntegrity
	}

	var captured bool
	err := s.scope.Scan(ctx, s.pool, originalBookCoverage, []any{lease.RequestID, lease.OwnerID, lease.AccountID}, &captured)
	if err != nil {
		return accountdelete.Lease{}, unavailable(err)
	}
	if !captured {
		return accountdelete.Lease{}, accountdelete.ErrIntegrity
	}

	advanced := lease
	err = s.scope.Scan(ctx, s.pool, startAccountCancellation, accountLeaseIdentity(lease), &advanced.Version, &advanced.Phase)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, windowErr := s.executionWindow(ctx, lease); windowErr != nil {
			return accountdelete.Lease{}, windowErr
		}
		return accountdelete.Lease{}, accountdelete.ErrLeaseLost
	}
	if err != nil {
		return accountdelete.Lease{}, unavailable(err)
	}
	return advanced, nil
}

func (s Store) loadBooks(ctx context.Context, lease accountdelete.Lease, afterBookID int64, limit int) ([]accountdelete.BookWork, error) {
	books := make([]accountdelete.BookWork, 0, limit)
	err := s.scope.ReadRows(ctx, s.pool, accountBookPlan,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID, afterBookID, limit, lease.Generation}, func(rows pgx.Rows) error {
			for rows.Next() {
				var book accountdelete.BookWork
				if err := rows.Scan(&book.BookID, &book.Generation, &book.IndependentRequestID, &book.Disposition, &book.ProofRecorded); err != nil {
					return err
				}
				books = append(books, book)
			}
			return nil
		})
	if err != nil {
		return nil, unavailable(err)
	}
	return books, nil
}
