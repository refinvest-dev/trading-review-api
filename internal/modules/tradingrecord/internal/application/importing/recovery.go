package importing

import (
	"context"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

// replayPreparedFailure makes one bounded, replay-only check after advisory miss.
// The exact miss control forces rollback, including a provisional namespace row.
func (s *Service) replayPreparedFailure(
	ctx context.Context,
	owner account.OwnerID,
	parent book.ID,
	cmd command.Command,
	preparationErr error,
) (command.Result, error) {
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}
	probe, cancel := context.WithTimeout(ctx, s.probeTimeout)
	defer cancel()
	var result command.Result
	err := s.withTx(probe, func(ctx context.Context, store persistence.ImportCreationStore) error {
		if store == nil {
			return command.ErrUnavailable
		}
		claim, err := store.AcquireFence(ctx, owner, cmd.Key)
		if err != nil {
			return err
		}
		if err := parentGuard(ctx, store, owner, parent); err != nil {
			return err
		}
		if claim.New {
			return persistence.ErrNoCreationReceipt
		}
		result, err = replay(ctx, store, owner, parent, cmd, claim)
		return err
	})
	if err == persistence.ErrNoCreationReceipt {
		if cause := probe.Err(); cause != nil {
			return command.Result{}, cause
		}
		return command.Result{}, preparationErr
	}
	if err != nil {
		return command.Result{}, err
	}
	return result, nil
}
