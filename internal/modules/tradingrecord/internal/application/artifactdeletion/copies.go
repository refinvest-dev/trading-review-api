package artifactdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

// NewRawCopyStep handles one captured copy per claim. Without a copy that this
// claim may purge, it asks for the TEMPORARY_COPIES checkpoint instead.
func NewRawCopyStep(execute artifactdelete.Execution, purge artifactdelete.PurgeCopy) artifactdelete.ProcessCopies {
	return func(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CopyProgress, error) {
		plan, err := execute.PlanCopy(ctx, lease)
		if err != nil {
			return artifactdelete.CopyProgress{}, err
		}
		if plan.Target == nil {
			checkpoint, err := execute.VerifyTemporaryCopies(ctx, lease)
			if err != nil {
				return artifactdelete.CopyProgress{}, err
			}
			return artifactdelete.CopyProgress{Checkpoint: checkpoint}, nil
		}

		// The plan transaction has ended. File work must finish within both the
		// lease and the original deletion deadline.
		call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
		defer cancel()
		if err := call.Err(); err != nil {
			return artifactdelete.CopyProgress{}, err
		}
		result, err := purge(call, *plan.Target)
		if err != nil {
			return artifactdelete.CopyProgress{}, err
		}
		if err := call.Err(); err != nil {
			return artifactdelete.CopyProgress{}, err
		}

		if err := execute.FinishCopy(ctx, lease, *plan.Target, result); err != nil {
			return artifactdelete.CopyProgress{}, err
		}

		return artifactdelete.CopyProgress{Copy: plan.Target}, nil
	}
}
