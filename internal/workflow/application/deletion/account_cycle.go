package deletion

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type AccountCycle struct {
	worker  *AccountWorker
	effects CleanupEffects
}

func NewAccountCycle(worker *AccountWorker, effects CleanupEffects) *AccountCycle {
	return &AccountCycle{worker: worker, effects: effects}
}

const accountWait = 5 * time.Second

// Tick processes one claimed request until an item, checkpoint, or defer yields
// the lease. Phase changes update the local version before proceeding.
func (c *AccountCycle) Tick(ctx context.Context, leaseFor time.Duration) error {
	lease, err := c.worker.Claim(ctx, leaseFor)
	if err != nil || lease == nil {
		return err
	}
	if lease.DeadlineReached {
		return c.deferAccount(ctx, *lease, accountWait)
	}
	err = c.advance(ctx, lease)
	if errors.Is(err, accountdelete.ErrExecutionDeadline) || errors.Is(err, accountdelete.ErrBookProofUnconfirmed) {
		return c.deferAccount(ctx, *lease, accountWait)
	}
	return err
}

func (c *AccountCycle) advance(ctx context.Context, lease *accountdelete.Lease) error {
	if lease.Phase == accountdelete.PhaseRequested {
		plan, err := c.worker.Plan(ctx, *lease, 0, 1)
		if err != nil {
			return err
		}
		*lease = plan.Lease
	}

	switch lease.Phase {
	case accountdelete.PhaseCancellingJobs:
		entered, err := c.cancelAndVerify(ctx, *lease)
		if err != nil || entered == nil {
			return err
		}
		*lease = *entered
		return c.purgePrimary(ctx, lease)
	case accountdelete.PhasePurgingPrimary:
		return c.purgePrimary(ctx, lease)
	case accountdelete.PhasePurgingObjects:
		_, err := c.worker.Complete(ctx, *lease)
		return err
	default:
		return accountdelete.ErrInvalidArgument
	}
}

func (c *AccountCycle) purgePrimary(ctx context.Context, lease *accountdelete.Lease) error {
	started, err := c.worker.BeginObjectPurge(ctx, *lease)
	if err != nil {
		return err
	}
	if started != nil {
		*lease = *started
		_, err := c.worker.Complete(ctx, *lease)
		return err
	}

	result, err := c.worker.PurgePrimary(ctx, *lease)
	if err != nil || result == bookdelete.PrimaryPurgeRecorded {
		return err
	}
	result, err = c.worker.PurgeInternalBookPrimary(ctx, *lease)
	if err != nil || result == bookdelete.PrimaryPurgeRecorded {
		return err
	}
	if result == bookdelete.PrimaryPurgeUnconfirmed {
		return c.deferAccount(ctx, *lease, accountWait)
	}

	copyResult, err := c.worker.ProcessInternalRawObject(ctx, *lease, c.effects.RawObject)
	if err != nil || copyResult != bookdelete.CopyNoWork {
		return err
	}
	raw, err := c.worker.VerifyInternalRawStorage(ctx, *lease)
	if err != nil || raw == bookdelete.RawStorageRecorded {
		return err
	}
	derived, err := c.worker.VerifyInternalDerivedResults(ctx, *lease)
	if err != nil || derived == accountdelete.DerivedRecorded {
		return err
	}
	return c.deferAccount(ctx, *lease, accountWait)
}

func (c *AccountCycle) deferAccount(ctx context.Context, lease accountdelete.Lease, delay time.Duration) error {
	_, err := c.worker.Defer(ctx, lease, delay)
	return err
}
