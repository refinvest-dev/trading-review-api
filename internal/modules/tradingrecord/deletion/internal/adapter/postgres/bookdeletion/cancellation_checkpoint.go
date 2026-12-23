package bookdeletion

import (
	"context"
	"math"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type cancellationEvidence struct {
	ready     bool
	recorded  bool
	lastProof time.Time
}

func (s *Store) loadCancellationEvidence(ctx context.Context, lease bookdelete.Lease, query string) (cancellationEvidence, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return cancellationEvidence{}, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return cancellationEvidence{}, unavailable(err)
	}

	parentID, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return cancellationEvidence{}, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return cancellationEvidence{}, err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return cancellationEvidence{}, err
	}

	var evidence cancellationEvidence
	var valid bool
	var checkpoint *time.Time
	err = s.scope.Scan(ctx, s.pool, query,
		[]any{lease.RequestID, int64(parentID), lease.BookID, lease.OwnerID},
		&valid, &evidence.ready, &evidence.lastProof, &checkpoint)
	if err != nil {
		return cancellationEvidence{}, unavailable(err)
	}
	if !valid {
		return cancellationEvidence{}, bookdelete.ErrIntegrity
	}

	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return cancellationEvidence{}, err
	}
	if checkpoint != nil {
		if !evidence.ready || checkpoint.Before(evidence.lastProof) {
			return cancellationEvidence{}, bookdelete.ErrIntegrity
		}
		evidence.recorded = true
	}

	return evidence, nil
}

// analysisRemovable holds a checkpoint back while Analysis cannot prove that a
// captured Run left nothing outside the database.
func (s *Store) analysisRemovable(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	if s.runs.Removable == nil {
		return false, bookdelete.ErrIntegrity
	}

	return s.runs.Removable(ctx, lease)
}

// Keep the checkpoint and lease release in the caller's cancellation transaction.
func (s *Store) recordCancellationCheckpoint(ctx context.Context, lease bookdelete.Lease, component string, lastProof time.Time) error {
	if lease.Version == math.MaxInt64 {
		return bookdelete.ErrIntegrity
	}

	at, err := s.finishCancellationLease(ctx, lease, 0)
	if err != nil {
		return err
	}
	if at.Before(lastProof) {
		return bookdelete.ErrIntegrity
	}

	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,$2,$3)`, lease.RequestID, component, at)
	if err != nil {
		return unavailable(err)
	}
	if inserted != 1 {
		return bookdelete.ErrIntegrity
	}

	return nil
}
