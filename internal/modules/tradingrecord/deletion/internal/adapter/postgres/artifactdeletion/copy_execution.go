package artifactdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

const (
	copiesCheckpoint = "TEMPORARY_COPIES"
	copyRetryDelay   = 5 * time.Second
)

// PlanCopy returns one captured copy that this claim may purge now. A copy that
// still waits for another proof is not offered, so the caller defers the request.
func (s *Store) PlanCopy(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CopyPlan, error) {
	state, unresolved, err := s.lockNormalization(ctx, lease)
	if err != nil {
		return artifactdelete.CopyPlan{}, err
	}
	target, err := s.nextCopy(ctx, state)
	if err != nil {
		return artifactdelete.CopyPlan{}, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.CopyPlan{}, err
	}

	return artifactdelete.CopyPlan{
		Target: target, ExecuteBefore: earliest(state.lease.ExpiresAt, state.deadline), Unresolved: unresolved,
	}, nil
}

// FinishCopy stores the file adapter's result for exactly the copy that the
// current claim is still allowed to handle. Absence and the lease release commit together.
func (s *Store) FinishCopy(ctx context.Context, lease artifactdelete.Lease, target artifactdelete.CopyTarget, result artifactdelete.CopyResult) error {
	if lease.Version == math.MaxInt64 || (result != artifactdelete.CopyAbsent && result != artifactdelete.CopyPending) {
		return artifactdelete.ErrIntegrity
	}

	state, unresolved, err := s.lockNormalization(ctx, lease)
	if err != nil {
		return err
	}
	current, err := s.nextCopy(ctx, state)
	if err != nil {
		return err
	}
	if current == nil || *current != target || (result == artifactdelete.CopyAbsent && unresolved) {
		return artifactdelete.ErrIntegrity
	}

	var delay time.Duration
	if result == artifactdelete.CopyPending {
		delay = copyRetryDelay
	}
	checkedAt, _, err := s.yieldExecution(ctx, state, delay, false)
	if err != nil || result == artifactdelete.CopyPending {
		return err
	}

	scopeID, role := copyScope(target)
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_copy_tasks SET verified_at=$3
WHERE request_id=$1 AND scope_type=$4 AND scope_id=$2 AND artifact_role=$5 AND verified_at IS NULL`,
		lease.RequestID, scopeID, checkedAt, string(target.Kind), role)
	if err != nil {
		return storageError(err)
	}
	if updated != 1 {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

// VerifyTemporaryCopies records the component only when the captured set is
// exactly the Raw slot, the artifact namespace and every affected Run, all with
// valid proof times, and the Go upload candidate for this artifact is gone.
func (s *Store) VerifyTemporaryCopies(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CheckpointResult, error) {
	state, unresolved, err := s.lockNormalization(ctx, lease)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}

	var exact, pending, invalid, invalidCheckpoint, candidate bool
	var lastProof, checkpoint *time.Time
	err = s.scope.Scan(ctx, s.pool, `
WITH expected AS (`+expectedCopies+`), actual AS (
    SELECT scope_type::text,scope_id::text,artifact_role::text FROM trading_deletion_copy_tasks WHERE request_id=$1
)
SELECT (SELECT count(*) FROM expected)=(SELECT count(*) FROM actual)
       AND NOT EXISTS (SELECT 1 FROM (SELECT * FROM expected EXCEPT SELECT * FROM actual) missing)
       AND NOT EXISTS (SELECT 1 FROM (SELECT * FROM actual EXCEPT SELECT * FROM expected) extra),
       EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=r.id AND c.verified_at IS NULL),
       EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=r.id
           AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at OR NOT isfinite(c.verified_at))),
       (SELECT max(c.verified_at) FROM trading_deletion_copy_tasks c WHERE c.request_id=r.id),
       (SELECT c.verified_at FROM trading_deletion_checkpoints c WHERE c.request_id=r.id AND c.component=$2),
       EXISTS (SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id AND c.component=$2
           AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at OR NOT isfinite(c.verified_at))),
       EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.artifact_id=r.target_id)
FROM trading_deletion_requests r WHERE r.id=$1`,
		[]any{lease.RequestID, copiesCheckpoint},
		&exact, &pending, &invalid, &lastProof, &checkpoint, &invalidCheckpoint, &candidate)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}
	if !exact || invalid || invalidCheckpoint ||
		(checkpoint != nil && (pending || unresolved || candidate || (lastProof != nil && checkpoint.Before(*lastProof)))) {
		return artifactdelete.CheckpointPending, artifactdelete.ErrIntegrity
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.CheckpointPending, err
	}
	if checkpoint != nil {
		return artifactdelete.CheckpointAlreadyRecorded, nil
	}
	if pending || unresolved || candidate {
		return artifactdelete.CheckpointPending, nil
	}

	at, _, err := s.yieldExecution(ctx, state, 0, false)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}
	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,$2,$3)`,
		lease.RequestID, copiesCheckpoint, at)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}

	return artifactdelete.CheckpointRecorded, nil
}

func (s *Store) nextCopy(ctx context.Context, state executionState) (*artifactdelete.CopyTarget, error) {
	var invalid bool
	var target artifactdelete.CopyTarget
	err := s.scope.Scan(ctx, s.pool, nextRawCopy,
		[]any{state.lease.RequestID, state.lease.AccountID, state.lease.OwnerID, state.lease.Generation},
		&invalid, &target.Kind, &target.ArtifactID, &target.SessionID, &target.Role, &target.ObjectKey, &target.RunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	if invalid {
		return nil, artifactdelete.ErrIntegrity
	}

	return &target, nil
}

func copyScope(target artifactdelete.CopyTarget) (scopeID, role string) {
	switch target.Kind {
	case artifactdelete.CopyRawSlot:
		return itoa(target.SessionID), target.Role
	case artifactdelete.CopyArtifact:
		return itoa(target.ArtifactID), ""
	default:
		return target.RunID, ""
	}
}
