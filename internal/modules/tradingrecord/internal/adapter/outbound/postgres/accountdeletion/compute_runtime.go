package accountdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s Store) verifyComputeRuntime(ctx context.Context, lease accountdelete.Lease) (bookdelete.ComputeRuntimeResult, error) {
	const component = "COMPUTE_RUNTIME"

	evidence, err := s.loadCancellationCheckpoint(ctx, lease, accountComputeRuntime, component)
	if err != nil {
		return bookdelete.ComputeRuntimePending, err
	}
	if evidence.recorded {
		return bookdelete.ComputeRuntimeAlreadyRecorded, nil
	}
	if !evidence.ready {
		return bookdelete.ComputeRuntimePending, nil
	}
	if err := s.recordCancellationCheckpoint(ctx, lease, component); err != nil {
		return bookdelete.ComputeRuntimePending, err
	}
	return bookdelete.ComputeRuntimeRecorded, nil
}
