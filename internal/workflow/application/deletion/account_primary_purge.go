package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

// BeginPrimaryPurge returns nil when the cancellation checkpoints are pending.
// A successful entry retains the current token and expiry under the new version.
func (w *AccountWorker) BeginPrimaryPurge(ctx context.Context, lease accountdelete.Lease) (*accountdelete.Lease, error) {
	if !validAccountLease(lease) || lease.Phase == accountdelete.PhaseRequested {
		return nil, accountdelete.ErrInvalidArgument
	}

	var started *accountdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		started, err = record.BeginPrimaryPurge(ctx, lease)
		return err
	})
	if err != nil {
		return nil, err
	}
	return started, nil
}
