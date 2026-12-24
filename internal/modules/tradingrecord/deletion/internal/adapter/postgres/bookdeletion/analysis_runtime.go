package bookdeletion

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// PlanAnalysisRuntime asks Analysis, under the deletion locks, for one Run that Compute may hold.
func (s *Store) PlanAnalysisRuntime(ctx context.Context, lease bookdelete.Lease) (bookdelete.AnalysisRuntimePlan, error) {
	var plan bookdelete.AnalysisRuntimePlan
	if err := s.lockAnalysisRuntime(ctx, lease); err != nil {
		return plan, err
	}
	target, err := s.runs.NextRuntime(ctx, lease)
	if err != nil {
		return plan, err
	}
	executeBefore, err := s.cancellationExecutionWindow(ctx, lease)
	if err != nil {
		return plan, err
	}

	return bookdelete.AnalysisRuntimePlan{Target: target, ExecuteBefore: executeBefore}, nil
}

// FinishAnalysisRuntime releases the lease and, only for a confirmed absence, records it.
func (s *Store) FinishAnalysisRuntime(
	ctx context.Context, lease bookdelete.Lease,
	target bookdelete.AnalysisRuntimeTarget, result bookdelete.AnalysisRuntimeResult,
) error {
	if !result.Valid() || lease.Version == math.MaxInt64 {
		return bookdelete.ErrIntegrity
	}
	if err := s.lockAnalysisRuntime(ctx, lease); err != nil {
		return err
	}

	checkedAt, err := s.finishCancellationLease(ctx, lease, result.RetryAfter)
	if err != nil || result.VerifiedAbsentAt.IsZero() {
		return err
	}

	// The local confirmation time, not Compute's: it may replay an earlier one.
	return s.runs.RecordRuntime(ctx, lease, target, checkedAt)
}

func (s *Store) lockAnalysisRuntime(ctx context.Context, lease bookdelete.Lease) error {
	if s.runs.NextRuntime == nil || s.runs.RecordRuntime == nil {
		return bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return err
	}
	if _, err := s.lockExecutionScope(ctx, lease); err != nil {
		return err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return err
	}
	_, err := s.cancellationExecutionWindow(ctx, lease)

	return err
}
