package artifactdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

func NewRawNormalizationStep(
	execute artifactdelete.Execution,
	purge func(context.Context, artifactdelete.NormalizationTarget) (artifactdelete.NormalizationReceipt, error),
) artifactdelete.ProcessNormalization {
	return func(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.NormalizationProgress, error) {
		plan, err := execute.PlanNormalization(ctx, lease)
		if err != nil {
			return artifactdelete.NormalizationProgress{}, err
		}
		if plan.Target == nil {
			checkpoint, err := execute.VerifyComputeRuntime(ctx, lease)
			if err != nil {
				return artifactdelete.NormalizationProgress{}, err
			}
			return artifactdelete.NormalizationProgress{Checkpoint: checkpoint}, nil
		}

		// The plan transaction has ended. The outbound request must fit within
		// both the lease and the deletion deadline, and the client has its own budget.
		call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
		defer cancel()
		if err := call.Err(); err != nil {
			return artifactdelete.NormalizationProgress{}, err
		}
		receipt, err := purge(call, *plan.Target)
		if err != nil {
			return artifactdelete.NormalizationProgress{}, err
		}
		if err := call.Err(); err != nil {
			return artifactdelete.NormalizationProgress{}, err
		}

		if err := execute.FinishNormalization(ctx, lease, receipt); err != nil {
			return artifactdelete.NormalizationProgress{}, err
		}

		return artifactdelete.NormalizationProgress{Receipt: &receipt}, nil
	}
}
