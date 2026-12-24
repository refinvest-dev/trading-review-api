package accountdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// planAnalysisRuntime asks Analysis, under the Account locks, for one Run that Compute may hold.
func (s Store) planAnalysisRuntime(ctx context.Context, lease accountdelete.Lease) (bookdelete.AnalysisRuntimePlan, error) {
	var plan bookdelete.AnalysisRuntimePlan
	if err := s.lockAnalysisRuntime(ctx, lease); err != nil {
		return plan, err
	}
	target, err := s.runs.NextRuntime(ctx, lease)
	if err != nil {
		return plan, err
	}
	until, err := s.executionWindow(ctx, lease)
	if err != nil {
		return plan, err
	}

	return bookdelete.AnalysisRuntimePlan{Target: target, ExecuteBefore: until}, nil
}

// finishAnalysisRuntime releases the lease and, only for a confirmed absence, records it.
func (s Store) finishAnalysisRuntime(
	ctx context.Context, lease accountdelete.Lease,
	target bookdelete.AnalysisRuntimeTarget, result bookdelete.AnalysisRuntimeResult,
) error {
	if !result.Valid() {
		return bookdelete.ErrAnalysisRuntimeReceipt
	}
	if err := s.lockAnalysisRuntime(ctx, lease); err != nil {
		return err
	}

	checkedAt, err := s.yieldCancellation(ctx, lease, result.RetryAfter)
	if err != nil || result.VerifiedAbsentAt.IsZero() {
		return err
	}

	return s.runs.RecordRuntime(ctx, lease, target, checkedAt)
}

func (s Store) lockAnalysisRuntime(ctx context.Context, lease accountdelete.Lease) error {
	if s.runs.NextRuntime == nil || s.runs.RecordRuntime == nil {
		return accountdelete.ErrIntegrity
	}
	if err := s.lockCancellationInventory(ctx, lease, accountdelete.InternalBook{}); err != nil {
		return err
	}
	_, err := s.executionWindow(ctx, lease)

	return err
}
