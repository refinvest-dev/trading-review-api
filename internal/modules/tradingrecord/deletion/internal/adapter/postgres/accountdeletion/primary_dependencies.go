package accountdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s Store) primaryDependenciesReady(ctx context.Context, lease accountdelete.Lease) (bool, error) {
	state, err := s.internalBookPrimaryState(ctx, lease)
	if err != nil {
		return false, err
	}
	if state.recorded {
		if err := s.verifyRetainedInternalPrimary(ctx, lease); err != nil {
			return false, err
		}
		derived, err := s.readInternalDerivedEvidence(ctx, lease)
		if err != nil {
			return false, err
		}
		raw, err := s.readInternalRawEvidence(ctx, lease.RequestID)
		if err != nil {
			return false, err
		}
		if !derived.recorded || !raw.recorded {
			return false, nil
		}
	} else if state.count != 0 {
		return false, nil
	} else if err := s.requirePrimaryCancellationEvidence(ctx, lease); err != nil {
		return false, err
	}

	var clean bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT NOT EXISTS (SELECT 1 FROM trading_books WHERE account_id=$2)
       AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_account_deletion_tasks WHERE request_id=$1)`,
		[]any{lease.RequestID, lease.AccountID}, &clean)
	if err != nil {
		return false, unavailable(err)
	}
	if !clean {
		return false, accountdelete.ErrIntegrity
	}
	return true, nil
}

func (s Store) requirePrimaryCancellationEvidence(ctx context.Context, lease accountdelete.Lease) error {
	runtime, err := s.readCancellationCheckpoint(ctx, lease, accountComputeRuntime, computeRuntimeComponent)
	if err != nil {
		return err
	}
	copies, err := s.readCancellationCheckpoint(ctx, lease, accountTemporaryCopies, temporaryCopiesComponent)
	if err != nil {
		return err
	}
	if !runtime.recorded || !copies.recorded {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func (s Store) verifyPrimaryBookDependencies(ctx context.Context, lease accountdelete.Lease, verify bookdelete.VerifyCompletedBook) error {
	const pageSize = 100
	var after int64
	for {
		ids := make([]int64, 0, pageSize)
		err := s.scope.ReadRows(ctx, s.pool, `
SELECT book_id FROM trading_account_deletion_books
WHERE request_id=$1 AND independent_request_id IS NOT NULL AND book_id>$2 ORDER BY book_id LIMIT $3`,
			[]any{lease.RequestID, after, pageSize}, func(rows pgx.Rows) error {
				for rows.Next() {
					var id int64
					if err := rows.Scan(&id); err != nil {
						return err
					}
					ids = append(ids, id)
				}
				return rows.Err()
			})
		if err != nil {
			return unavailable(err)
		}
		for _, id := range ids {
			ref, err := s.loadCompletedBookDependency(ctx, lease, id)
			if err != nil {
				return err
			}
			if err := s.requireVerifiedBookReceipt(ctx, lease, ref); err != nil {
				return err
			}
			if err := verify(ctx, ref); err != nil {
				return err
			}
			after = id
		}
		if len(ids) < pageSize {
			return nil
		}
	}
}

func (s Store) requireVerifiedBookReceipt(ctx context.Context, lease accountdelete.Lease, ref bookdelete.CompletedBook) error {
	var at time.Time
	err := s.scope.Scan(ctx, s.pool, readRecordedBookDependency,
		[]any{lease.RequestID, ref.BookID, lease.Generation, ref.RequestID, ref.Generation, ref.Version, ref.CompletedAt}, &at)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && at.Before(ref.CompletedAt)) {
		return accountdelete.ErrBookProofUnconfirmed
	}
	if err != nil {
		return unavailable(err)
	}
	return nil
}

func (s Store) verifyAccountPrimaryAbsent(ctx context.Context, lease accountdelete.Lease) error {
	var absent bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT NOT EXISTS(SELECT 1 FROM trading_accounts WHERE id=$1)
   AND NOT EXISTS(SELECT 1 FROM trading_books WHERE account_id=$1)`, []any{lease.AccountID}, &absent)
	if err != nil {
		return unavailable(err)
	}
	if !absent {
		return accountdelete.ErrIntegrity
	}
	return nil
}
