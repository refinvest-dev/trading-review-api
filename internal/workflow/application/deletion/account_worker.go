package deletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

// AccountWorker coordinates one transaction per execution step.
type AccountWorker struct {
	withTx             RunAccountExecution
	withParticipantsTx RunAccountDeletionParticipants
}

type RunAccountExecution func(context.Context, func(context.Context, accountdelete.Execution) error) error

func NewAccountWorker(withTx RunAccountExecution, withParticipantsTx RunAccountDeletionParticipants) *AccountWorker {
	return &AccountWorker{withTx: withTx, withParticipantsTx: withParticipantsTx}
}

func (w *AccountWorker) Claim(ctx context.Context, leaseFor time.Duration) (*accountdelete.Lease, error) {
	if leaseFor <= 0 || leaseFor%time.Millisecond != 0 {
		return nil, accountdelete.ErrInvalidArgument
	}

	var lease *accountdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		lease, err = record.Claim(ctx, leaseFor)
		return err
	})
	if err != nil {
		return nil, err
	}
	return lease, nil
}

func (w *AccountWorker) Plan(ctx context.Context, lease accountdelete.Lease, afterBookID int64, limit int) (accountdelete.Plan, error) {
	if !validAccountLease(lease) || afterBookID < 0 || limit < 1 || limit > 100 ||
		!accountPlanningPhase(lease.Phase) || (lease.Phase == accountdelete.PhaseRequested && afterBookID != 0) {
		return accountdelete.Plan{}, accountdelete.ErrInvalidArgument
	}

	var plan accountdelete.Plan
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		plan, err = record.Plan(ctx, lease, afterBookID, limit)
		return err
	})
	if err != nil {
		return accountdelete.Plan{}, err
	}
	return plan, nil
}

// Defer yields a normally waiting lease. Reaching the original deadline closes
// that Account request as failed and leaves its cleanup obligations in place.
func (w *AccountWorker) Defer(ctx context.Context, lease accountdelete.Lease, delay time.Duration) (accountdelete.DeferResult, error) {
	if !validAccountLease(lease) || delay <= 0 || delay%time.Millisecond != 0 {
		return accountdelete.DeferResult{}, accountdelete.ErrInvalidArgument
	}

	var result accountdelete.DeferResult
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		result, err = record.Defer(ctx, lease, delay)
		return err
	})
	if err != nil {
		return accountdelete.DeferResult{}, err
	}
	return result, nil
}

func validAccountLease(lease accountdelete.Lease) bool {
	return lease.RequestID > 0 && lease.OwnerID > 0 && lease.AccountID > 0 &&
		lease.Generation > 0 && lease.Version >= 0 && lease.Token != [16]byte{} &&
		(accountPlanningPhase(lease.Phase) || lease.Phase == accountdelete.PhasePurgingPrimary ||
			lease.Phase == accountdelete.PhasePurgingObjects)
}

func accountPlanningPhase(phase string) bool {
	return phase == accountdelete.PhaseRequested || phase == accountdelete.PhaseCancellingJobs
}
