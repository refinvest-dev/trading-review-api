package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BookPreparation is valid inside the admission transaction. A new target still
// needs inventory and durable acceptance before the Workflow may return success.
type BookPreparation struct {
	Existing *bookdelete.Receipt
	Target   *bookdelete.Target
}

// PrepareBook uses the approved revision from the Book DELETE authority check.
// The caller binds record to the same transaction that will perform admission.
func PrepareBook(ctx context.Context, record bookdelete.Admission, cmd bookdelete.Command, revision int64) (BookPreparation, error) {
	if err := cmd.Validate(); err != nil {
		return BookPreparation{}, err
	}
	if err := record.LockMemberAuthority(ctx, cmd.OwnerID, revision); err != nil {
		return BookPreparation{}, err
	}
	if err := record.LockKey(ctx, cmd); err != nil {
		return BookPreparation{}, err
	}

	existing, err := record.Replay(ctx, cmd)
	if err != nil {
		return BookPreparation{}, err
	}
	if existing != nil {
		return BookPreparation{Existing: existing}, nil
	}

	target, err := record.LockTarget(ctx, cmd.OwnerID, cmd.BookID)
	if err != nil {
		return BookPreparation{}, err
	}

	return BookPreparation{Target: &target}, nil
}
