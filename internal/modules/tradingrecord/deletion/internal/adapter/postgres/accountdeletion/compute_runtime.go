package accountdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s Store) verifyComputeRuntime(ctx context.Context, lease accountdelete.Lease) (bookdelete.ComputeRuntimeResult, error) {
	evidence, err := s.loadCancellationCheckpoint(ctx, lease, accountComputeRuntime, computeRuntimeComponent)
	if err != nil {
		return bookdelete.ComputeRuntimePending, err
	}
	if evidence.recorded {
		return bookdelete.ComputeRuntimeAlreadyRecorded, nil
	}
	if !evidence.ready {
		return bookdelete.ComputeRuntimePending, nil
	}
	removable, err := s.analysisRemovable(ctx, lease)
	if err != nil || !removable {
		return bookdelete.ComputeRuntimePending, err
	}
	if err := s.recordCancellationCheckpoint(ctx, lease, computeRuntimeComponent); err != nil {
		return bookdelete.ComputeRuntimePending, err
	}
	return bookdelete.ComputeRuntimeRecorded, nil
}
