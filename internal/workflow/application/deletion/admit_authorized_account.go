package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

// AdmitAuthorizedAccount checks replay and the live target before preparing an
// ID. First admission repeats every authority and scope check in its write Tx.
func AdmitAuthorizedAccount(
	ctx context.Context, withTx RunAccountAdmission, nextID func(context.Context) (int64, error),
	cmd accountdelete.Command, revision int64,
) (accountdelete.Receipt, error) {
	if err := validateAccountAdmission(cmd, revision); err != nil {
		return accountdelete.Receipt{}, err
	}
	var existing *accountdelete.Receipt
	err := withTx(ctx, func(ctx context.Context, participants AccountParticipants) error {
		var err error
		existing, _, err = prepareAccount(ctx, participants, cmd, revision)
		return err
	})
	if errors.Is(err, accountdelete.ErrOutcomeUnknown) {
		return accountdelete.Receipt{}, accountdelete.ErrUnavailable
	}
	if err != nil {
		return accountdelete.Receipt{}, err
	}
	if existing != nil {
		return *existing, nil
	}

	id, err := nextID(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return accountdelete.Receipt{}, err
		}
		return accountdelete.Receipt{}, accountdelete.ErrUnavailable
	}
	if id <= 0 {
		return accountdelete.Receipt{}, accountdelete.ErrIntegrity
	}
	return AdmitAccount(ctx, withTx, cmd, revision, id)
}
