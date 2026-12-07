package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// AdmitAuthorizedBook starts with a locked replay lookup. Its miss permits ID
// preparation. AdmitBook repeats the authority, key and target checks before writing.
func AdmitAuthorizedBook(
	ctx context.Context,
	withTx RunBookAdmission,
	nextID func(context.Context) (int64, error),
	cmd bookdelete.Command,
	revision int64,
) (bookdelete.Receipt, error) {
	var existing *bookdelete.Receipt
	err := withTx(ctx, func(ctx context.Context, participants BookParticipants) error {
		prepared, err := PrepareBook(ctx, participants.Record, cmd, revision)
		existing = prepared.Existing
		return err
	})
	if errors.Is(err, bookdelete.ErrOutcomeUnknown) {
		// The first Tx only reads and locks. It has no new admission outcome.
		return bookdelete.Receipt{}, bookdelete.ErrUnavailable
	}
	if err != nil {
		return bookdelete.Receipt{}, err
	}
	if existing != nil {
		return *existing, nil
	}

	id, err := nextID(ctx)
	if err != nil {
		for _, kind := range []error{context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, kind) {
				return bookdelete.Receipt{}, kind
			}
		}
		return bookdelete.Receipt{}, bookdelete.ErrUnavailable
	}
	if id <= 0 {
		return bookdelete.Receipt{}, bookdelete.ErrIntegrity
	}

	return AdmitBook(ctx, withTx, cmd, revision, id)
}
