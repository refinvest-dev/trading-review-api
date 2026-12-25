package application

import (
	"context"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
)

// replayPreparedFailure makes one bounded, replay-only check after advisory miss.
// The exact miss control forces rollback, including a provisional namespace row.
func (s *Service) replayPreparedFailure(
	ctx context.Context,
	req creationRequest,
	preparationErr error,
) (command.Result, error) {
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}
	probe, cancel := context.WithTimeout(ctx, s.probeTimeout)
	defer cancel()
	var result command.Result
	err := s.withTx(probe, func(ctx context.Context, store port.ImportCreationStore) error {
		if store == nil {
			return command.ErrUnavailable
		}
		claim, err := store.AcquireFence(ctx, req.owner, req.Key)
		if err != nil {
			return err
		}
		if _, err := loadParent(ctx, store, req); err != nil {
			return err
		}
		if claim.New {
			return port.ErrNoCreationReceipt
		}
		result, err = replay(ctx, store, req, claim)
		return err
	})
	if err == port.ErrNoCreationReceipt {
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
