package accountdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

func (s Store) nextCancellationBook(ctx context.Context, lease accountdelete.Lease, work accountdelete.CancellationWork) (*accountdelete.InternalBook, error) {
	var query string
	args := cancellationInventoryArgs(lease)
	switch work {
	case accountdelete.VerifyIndependentBook:
		query = nextIndependentBookProof
	case accountdelete.CancelInternalNormalization:
		query = nextBookWithPendingRuntime
	case accountdelete.RemoveInternalCopy:
		query = nextBookWithReadyCopy
	default:
		return nil, accountdelete.ErrInvalidArgument
	}

	if err := s.lockCancellationInventory(ctx, lease, accountdelete.InternalBook{}); err != nil {
		return nil, err
	}
	var book accountdelete.InternalBook
	err := s.scope.Scan(ctx, s.pool, query, args, &book.ID, &book.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}
	return &book, nil
}

// Selection is a hint. The real operations validate authority and evidence
// under the same Account control before accepting an external effect or proof.
const nextIndependentBookProof = `
SELECT b.book_id,b.book_generation
FROM trading_account_deletion_books b
JOIN trading_deletion_requests r ON r.id=b.independent_request_id AND r.target_id=b.book_id
    AND r.owner_member_id=$2 AND r.deletion_generation=b.book_generation AND ` + originalBookRequest + `
JOIN trading_book_deletion_parents p ON p.request_id=r.id AND p.account_id=$3
    AND p.owner_member_id=$2 AND p.book_id=b.book_id AND p.deletion_generation=b.book_generation
WHERE b.request_id=$1 AND NOT b.requires_recovery AND r.state='COMPLETED'
    AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_book_proofs e WHERE e.request_id=b.request_id
        AND e.book_id=b.book_id AND e.account_generation=$4 AND e.book_request_id=r.id
        AND e.book_generation=b.book_generation AND e.book_version=r.version AND e.book_completed_at=r.completed_at)
ORDER BY b.book_id LIMIT 1`

const nextBookWithPendingRuntime = accountCancellationInventory + `
SELECT w.book_id,w.book_generation
FROM trading_account_deletion_books w JOIN internal_books b ON b.id=w.book_id
WHERE w.request_id=$1 AND EXISTS (
    SELECT 1 FROM trading_deletion_runtime_tasks t JOIN sessions s ON s.id=t.session_id
    WHERE t.request_id=$1 AND s.trading_book_id=w.book_id AND t.current_deletion_generation=$4 AND t.verified_at IS NULL)
ORDER BY w.book_id LIMIT 1`

const nextBookWithReadyCopy = temporaryInventory + internalReadyCopies + `
SELECT w.book_id,w.book_generation
FROM trading_account_deletion_books w
WHERE w.request_id=$1 AND EXISTS (SELECT 1 FROM ready_copies c WHERE c.book_id=w.book_id)
    AND EXISTS (SELECT 1 FROM inventory_check WHERE valid)
ORDER BY w.book_id LIMIT 1`
