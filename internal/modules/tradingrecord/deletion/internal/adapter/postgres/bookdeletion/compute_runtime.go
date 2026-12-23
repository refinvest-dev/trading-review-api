package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) VerifyComputeRuntime(ctx context.Context, lease bookdelete.Lease) (bookdelete.ComputeRuntimeResult, error) {
	evidence, err := s.loadCancellationEvidence(ctx, lease, s.kind.computeRuntime)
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

	if err := s.recordCancellationCheckpoint(ctx, lease, "COMPUTE_RUNTIME", evidence.lastProof); err != nil {
		return bookdelete.ComputeRuntimePending, err
	}

	return bookdelete.ComputeRuntimeRecorded, nil
}
