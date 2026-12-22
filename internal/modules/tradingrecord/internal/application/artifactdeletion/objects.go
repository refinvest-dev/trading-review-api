package artifactdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

// NewRawObjectStep handles the adopted original in the object phase. Without
// an original that this claim may purge, it asks for the RAW_OBJECTS checkpoint.
func NewRawObjectStep(execute artifactdelete.Execution, purge artifactdelete.PurgeRawObject) artifactdelete.ProcessRawObjects {
	return func(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.RawObjectProgress, error) {
		plan, err := execute.PlanRawObject(ctx, lease)
		if err != nil {
			return artifactdelete.RawObjectProgress{}, err
		}
		if plan.Target == nil {
			checkpoint, err := execute.VerifyRawObjects(ctx, lease)
			if err != nil {
				return artifactdelete.RawObjectProgress{}, err
			}
			return artifactdelete.RawObjectProgress{Checkpoint: checkpoint}, nil
		}

		// The plan transaction has ended. File work must finish within both the
		// lease and the original deletion deadline.
		call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
		defer cancel()
		if err := call.Err(); err != nil {
			return artifactdelete.RawObjectProgress{}, err
		}
		result, err := purge(call, *plan.Target)
		if err != nil {
			return artifactdelete.RawObjectProgress{}, err
		}
		if err := call.Err(); err != nil {
			return artifactdelete.RawObjectProgress{}, err
		}
		if err := execute.FinishRawObject(ctx, lease, *plan.Target, result); err != nil {
			return artifactdelete.RawObjectProgress{}, err
		}

		return artifactdelete.RawObjectProgress{Object: plan.Target}, nil
	}
}
