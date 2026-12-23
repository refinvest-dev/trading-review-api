package accountdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

const (
	computeRuntimeComponent  = "COMPUTE_RUNTIME"
	temporaryCopiesComponent = "TEMPORARY_COPIES"
)

type cancellationEvidence struct {
	ready    bool
	recorded bool
}

// analysisRemovable holds a checkpoint back while Analysis cannot prove that a
// captured Run left nothing outside the database.
func (s Store) analysisRemovable(ctx context.Context, lease accountdelete.Lease) (bool, error) {
	if s.runs.Removable == nil {
		return false, accountdelete.ErrIntegrity
	}

	return s.runs.Removable(ctx, lease)
}

func (s Store) loadCancellationCheckpoint(
	ctx context.Context, lease accountdelete.Lease, query, component string,
) (cancellationEvidence, error) {
	if err := s.lockCancellationInventory(ctx, lease, accountdelete.InternalBook{}); err != nil {
		return cancellationEvidence{}, err
	}
	evidence, err := s.readCancellationCheckpoint(ctx, lease, query, component)
	if err != nil {
		return cancellationEvidence{}, err
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return cancellationEvidence{}, err
	}
	return evidence, nil
}

// The caller already holds the Account control, Account row and request locks.
func (s Store) readCancellationCheckpoint(
	ctx context.Context, lease accountdelete.Lease, query, component string,
) (cancellationEvidence, error) {
	var evidence cancellationEvidence
	var valid, checkpointValid bool
	args := append(cancellationInventoryArgs(lease), component)
	err := s.scope.Scan(ctx, s.pool, query, args, &valid, &evidence.ready, &evidence.recorded, &checkpointValid)
	if err := cancellationInventoryError(valid && checkpointValid, err); err != nil {
		return cancellationEvidence{}, err
	}
	if evidence.recorded && !evidence.ready {
		return cancellationEvidence{}, accountdelete.ErrIntegrity
	}
	return evidence, nil
}

func (s Store) recordCancellationCheckpoint(ctx context.Context, lease accountdelete.Lease, component string) error {
	checkedAt, err := s.yieldCancellation(ctx, lease, 0)
	if err != nil {
		return err
	}
	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,$2,$3)`,
		lease.RequestID, component, checkedAt)
	if err != nil {
		return unavailable(err)
	}
	return nil
}

func (s Store) lockCancellationInventory(ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook) error {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return unavailable(err)
	}
	if book.ID != 0 {
		return s.lockInternalBookExecution(ctx, lease, book)
	}
	if err := s.lockAccountRoot(ctx, lease); err != nil {
		return err
	}
	return s.lockCancellationRequest(ctx, lease)
}

func cancellationInventoryArgs(lease accountdelete.Lease) []any {
	return []any{lease.RequestID, lease.OwnerID, lease.AccountID, lease.Generation}
}

func cancellationInventoryError(valid bool, err error) error {
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !valid) {
		return accountdelete.ErrIntegrity
	}
	if err != nil {
		return unavailable(err)
	}
	return nil
}
