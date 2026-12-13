package accountdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindBookDependencyVerification(pool *pgxpool.Pool, scope *database.Scope) accountdelete.BookDependencyVerification {
	s := Store{pool: pool, scope: scope}
	return accountdelete.BookDependencyVerification{Resolve: s.resolveBookDependency, Record: s.recordBookDependency}
}

func (s Store) resolveBookDependency(ctx context.Context, offered accountdelete.Lease, bookID int64) (bookdelete.CompletedBook, error) {
	lease, err := s.lockLease(ctx, offered)
	if err != nil {
		return bookdelete.CompletedBook{}, err
	}
	if lease.Version != offered.Version || lease.Phase != offered.Phase {
		return bookdelete.CompletedBook{}, accountdelete.ErrLeaseLost
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return bookdelete.CompletedBook{}, err
	}

	return s.loadCompletedBookDependency(ctx, lease, bookID)
}

// The caller already holds the Account control and request locks.
func (s Store) loadCompletedBookDependency(ctx context.Context, lease accountdelete.Lease, bookID int64) (bookdelete.CompletedBook, error) {
	ref := bookdelete.CompletedBook{OwnerID: lease.OwnerID, AccountID: lease.AccountID, BookID: bookID}
	err := s.scope.Scan(ctx, s.pool, resolveCompletedBookDependency,
		[]any{lease.RequestID, lease.OwnerID, lease.AccountID, bookID},
		&ref.RequestID, &ref.Generation, &ref.Version, &ref.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.CompletedBook{}, accountdelete.ErrBookProofUnconfirmed
	}
	if err != nil {
		return bookdelete.CompletedBook{}, unavailable(err)
	}
	return ref, nil
}

func (s Store) recordBookDependency(ctx context.Context, lease accountdelete.Lease, ref bookdelete.CompletedBook) (accountdelete.BookDependencyProof, error) {
	if ref.OwnerID != lease.OwnerID || ref.AccountID != lease.AccountID {
		return accountdelete.BookDependencyProof{}, accountdelete.ErrBookProofUnconfirmed
	}

	result := accountdelete.BookDependencyProof{BookID: ref.BookID, BookRequestID: ref.RequestID}
	args := append(accountLeaseIdentity(lease), ref.BookID, ref.RequestID, ref.Generation, ref.Version, ref.CompletedAt)
	err := s.scope.Scan(ctx, s.pool, recordBookDependency, args, &result.VerifiedAt)
	if err == nil {
		return result, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.BookDependencyProof{}, unavailable(err)
	}

	// A retry after a lost COMMIT must see the same original verification.
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return accountdelete.BookDependencyProof{}, err
	}
	err = s.scope.Scan(ctx, s.pool, readRecordedBookDependency,
		[]any{lease.RequestID, ref.BookID, lease.Generation, ref.RequestID, ref.Generation, ref.Version, ref.CompletedAt},
		&result.VerifiedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.BookDependencyProof{}, accountdelete.ErrBookProofUnconfirmed
	}
	if err != nil {
		return accountdelete.BookDependencyProof{}, unavailable(err)
	}
	return result, nil
}

const resolveCompletedBookDependency = `
SELECT r.id,r.deletion_generation,r.version,r.completed_at
FROM trading_account_deletion_books w
JOIN trading_deletion_requests r ON r.id=w.independent_request_id AND r.owner_member_id=$2
    AND r.target_type='TRADING_BOOK' AND r.requested_scope='BOOK_SUBTREE' AND r.target_id=w.book_id
    AND r.remediation_of IS NULL AND r.deletion_generation=w.book_generation
JOIN trading_book_deletion_parents p ON p.request_id=r.id AND p.owner_member_id=r.owner_member_id
    AND p.account_id=$3 AND p.book_id=w.book_id AND p.deletion_generation=w.book_generation
JOIN trading_deleted_resources t ON t.deletion_request_id=r.id AND t.owner_member_id=r.owner_member_id
    AND t.target_type=r.target_type AND t.target_id=r.target_id
WHERE w.request_id=$1 AND w.book_id=$4 AND NOT w.requires_recovery
    AND r.state='COMPLETED' AND r.version>0 AND isfinite(r.completed_at)
    AND NOT EXISTS(SELECT 1 FROM trading_books WHERE id=w.book_id)
FOR SHARE OF w,r,p`

const recordBookDependency = decisionTime + `
INSERT INTO trading_account_deletion_book_proofs
    (request_id,book_id,account_generation,book_request_id,book_generation,book_version,book_completed_at,verified_at)
SELECT r.id,w.book_id,r.deletion_generation,w.independent_request_id,w.book_generation,$11,$12,decision.at
FROM trading_deletion_requests r
JOIN trading_account_deletion_books w ON w.request_id=r.id AND w.book_id=$8
    AND w.independent_request_id=$9 AND w.book_generation=$10 AND NOT w.requires_recovery
CROSS JOIN decision
WHERE ` + leaseIdentity + ` AND r.state='CANCELLING_JOBS'
    AND r.execution_lease_expires_at>decision.at AND ` + accountDeadline + `>decision.at
ON CONFLICT (request_id,book_id) DO NOTHING
RETURNING verified_at`

const readRecordedBookDependency = `
SELECT verified_at FROM trading_account_deletion_book_proofs
WHERE request_id=$1 AND book_id=$2 AND account_generation=$3
    AND book_request_id=$4 AND book_generation=$5 AND book_version=$6 AND book_completed_at=$7
    AND verified_at<=statement_timestamp()`
