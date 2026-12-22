package accountdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// verifyCompletionEvidence runs under the original Account control and request
// locks. Record and Analysis use the same transaction to certify the scope.
func (s Store) verifyCompletionEvidence(
	ctx context.Context, lease accountdelete.Lease, verifyAnalysis accountdelete.VerifyEmptyAnalysis,
	verifyBook bookdelete.VerifyCompletedBook,
) (bool, error) {
	if verifyAnalysis == nil || verifyBook == nil {
		return false, accountdelete.ErrInvalidArgument
	}
	if err := s.verifyAccountPrimaryAbsent(ctx, lease); err != nil {
		return false, err
	}

	var internal, valid bool
	err := s.scope.Scan(ctx, s.pool, retainedAccountCompletionEvidence,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID}, &internal, &valid)
	if err != nil {
		return false, unavailable(err)
	}
	if !valid {
		return false, accountdelete.ErrIntegrity
	}
	ready, err := s.primaryDependenciesReady(ctx, lease)
	if err != nil {
		return false, err
	}
	if !ready {
		return false, accountdelete.ErrIntegrity
	}
	if err := verifyAnalysis(ctx, lease); err != nil {
		return false, err
	}
	if err := s.verifyPrimaryBookDependencies(ctx, lease, verifyBook); err != nil {
		return false, err
	}
	return internal, nil
}

// Independent Book checkpoints stay with their originating request. Account
// rollups for a scope handled entirely by those receipts are written on entry.
const retainedAccountCompletionEvidence = `
WITH books AS (
    SELECT book_id,book_generation,independent_request_id,live_at_admission,requires_recovery
    FROM trading_account_deletion_books WHERE request_id=$1
), scope AS (
    SELECT count(*) FILTER (WHERE live_at_admission) AS live_count,
           count(*) FILTER (WHERE independent_request_id IS NULL)>0 AS internal,
           COALESCE(bool_or(requires_recovery),false) AS recovery
    FROM books
)
SELECT s.internal, r.book_count=s.live_count AND NOT s.recovery
    AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_unresolved_books WHERE request_id=$1)
    AND NOT EXISTS (
        SELECT 1 FROM trading_book_deletion_parents p JOIN trading_deletion_requests r ON r.id=p.request_id
        WHERE p.owner_member_id=$2 AND p.account_id=$3 AND ` + originalBookRequest + `
          AND NOT EXISTS (SELECT 1 FROM books b WHERE b.book_id=p.book_id
              AND b.independent_request_id=p.request_id AND b.book_generation=p.deletion_generation))
    AND NOT EXISTS (
        SELECT 1 FROM trading_deleted_resources t
        WHERE t.deletion_request_id=$1 AND t.target_type='TRADING_BOOK'
          AND (t.owner_member_id<>$2 OR NOT EXISTS (SELECT 1 FROM books b WHERE b.book_id=t.target_id
              AND b.independent_request_id IS NULL)))
    AND CASE WHEN s.internal THEN component.count=3
             WHEN r.state='PURGING_PRIMARY' THEN component.count=0
             ELSE component.count=3 AND component.distinct_times=1 AND component.after_primary END
FROM trading_deletion_requests r CROSS JOIN scope s
JOIN trading_deletion_checkpoints p ON p.request_id=r.id AND p.component='PRIMARY_DATA'
CROSS JOIN LATERAL (
    SELECT count(*) AS count, count(DISTINCT c.verified_at) AS distinct_times,
           COALESCE(bool_and(isfinite(c.verified_at)
             AND c.verified_at BETWEEN p.verified_at AND LEAST(r.updated_at,statement_timestamp())),false) AS after_primary
    FROM trading_deletion_checkpoints c
    WHERE c.request_id=r.id AND c.component IN ('DERIVED_RESULTS','RAW_OBJECTS','RAW_KEYS')
) component
WHERE r.id=$1`
