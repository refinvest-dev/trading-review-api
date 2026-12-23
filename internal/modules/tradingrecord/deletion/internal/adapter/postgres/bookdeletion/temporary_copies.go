package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) VerifyTemporaryCopies(ctx context.Context, lease bookdelete.Lease) (bookdelete.TemporaryCopiesResult, error) {
	evidence, err := s.loadCancellationEvidence(ctx, lease, s.kind.temporaryCopies)
	if err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}
	if evidence.recorded {
		return bookdelete.TemporaryCopiesAlreadyRecorded, nil
	}
	if !evidence.ready {
		return bookdelete.TemporaryCopiesPending, nil
	}
	removable, err := s.analysisRemovable(ctx, lease)
	if err != nil || !removable {
		return bookdelete.TemporaryCopiesPending, err
	}

	if err := s.recordCancellationCheckpoint(ctx, lease, "TEMPORARY_COPIES", evidence.lastProof); err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}

	return bookdelete.TemporaryCopiesRecorded, nil
}
