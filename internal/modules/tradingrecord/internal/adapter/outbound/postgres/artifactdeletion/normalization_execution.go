package artifactdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

const computeCheckpoint = "COMPUTE_RUNTIME"

func (s *Store) PlanNormalization(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.NormalizationPlan, error) {
	state, unresolved, err := s.lockNormalization(ctx, lease)
	if err != nil {
		return artifactdelete.NormalizationPlan{}, err
	}
	target, err := s.pendingRun(ctx, state)
	if err != nil {
		return artifactdelete.NormalizationPlan{}, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.NormalizationPlan{}, err
	}

	return artifactdelete.NormalizationPlan{
		Target: target, ExecuteBefore: earliest(state.lease.ExpiresAt, state.deadline),
		Unresolved: unresolved,
	}, nil
}

func (s *Store) FinishNormalization(ctx context.Context, lease artifactdelete.Lease, receipt artifactdelete.NormalizationReceipt) error {
	if receipt.VerifiedAbsentAt.IsZero() {
		if receipt.RetryAfter < time.Second || receipt.RetryAfter > time.Minute || receipt.RetryAfter%time.Second != 0 {
			return artifactdelete.ErrNormalizationProof
		}
	} else if receipt.RetryAfter != 0 {
		return artifactdelete.ErrNormalizationProof
	}

	state, _, err := s.lockNormalization(ctx, lease)
	if err != nil {
		return err
	}
	target, err := s.pendingRun(ctx, state)
	if err != nil {
		return err
	}
	if target == nil || *target != receipt.Target {
		return artifactdelete.ErrNormalizationProof
	}

	// The release and receipt persistence use the same transaction. The local
	// decision time is authoritative even when Compute replays prior absence.
	checkedAt, _, err := s.yieldExecution(ctx, state, receipt.RetryAfter, false)
	if err != nil || receipt.VerifiedAbsentAt.IsZero() {
		return err
	}
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_runtime_tasks SET verified_at=$6
WHERE request_id=$1 AND run_id=$2::text::uuid AND session_id=$3 AND deletion_generation=$4
    AND current_deletion_generation=$5 AND verified_at IS NULL`,
		target.RequestID, target.RunID, target.SessionID, target.SourceGeneration, target.Generation, checkedAt)
	if err != nil {
		return storageError(err)
	}
	if count == 0 {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) VerifyComputeRuntime(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CheckpointResult, error) {
	state, unresolved, err := s.lockNormalization(ctx, lease)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}

	var pending, invalid, invalidCheckpoint bool
	var lastProof, checkpoint *time.Time
	err = s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=r.id AND t.verified_at IS NULL),
       EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=r.id
           AND (t.verified_at<r.requested_at OR t.verified_at>r.updated_at OR NOT isfinite(t.verified_at))),
       (SELECT max(t.verified_at) FROM trading_deletion_runtime_tasks t WHERE t.request_id=r.id),
       (SELECT c.verified_at FROM trading_deletion_checkpoints c WHERE c.request_id=r.id AND c.component=$2),
       EXISTS (SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id AND c.component=$2
           AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at OR NOT isfinite(c.verified_at)))
FROM trading_deletion_requests r WHERE r.id=$1`,
		[]any{lease.RequestID, computeCheckpoint}, &pending, &invalid, &lastProof, &checkpoint, &invalidCheckpoint)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}
	if invalid || invalidCheckpoint || (checkpoint != nil && (pending || unresolved || (lastProof != nil && checkpoint.Before(*lastProof)))) {
		return artifactdelete.CheckpointPending, artifactdelete.ErrIntegrity
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.CheckpointPending, err
	}
	if checkpoint != nil {
		return artifactdelete.CheckpointAlreadyRecorded, nil
	}
	if pending || unresolved {
		return artifactdelete.CheckpointPending, nil
	}

	at, _, err := s.yieldExecution(ctx, state, 0, false)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}
	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,$2,$3)`,
		lease.RequestID, computeCheckpoint, at)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}

	return artifactdelete.CheckpointRecorded, nil
}

func (s *Store) lockNormalization(ctx context.Context, lease artifactdelete.Lease) (executionState, bool, error) {
	if lease.Phase != artifactdelete.PhaseCancellingJobs {
		return executionState{}, false, artifactdelete.ErrInvalidArgument
	}
	state, err := s.lockCurrentExecution(ctx, lease)
	if err != nil {
		return executionState{}, false, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return executionState{}, false, err
	}

	unresolved, err := s.verifyNormalizationInventory(ctx, lease.RequestID)
	if err != nil {
		return executionState{}, false, err
	}

	return state, unresolved, nil
}

func (s *Store) verifyNormalizationInventory(ctx context.Context, requestID int64) (bool, error) {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return false, storageError(err)
	}

	var sealed, unresolved bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT COALESCE(d.normalization_inventory_hash=`+normalizationInventoryHash+`,false),
       r.legacy_coverage_unknown OR cardinality(d.unresolved_run_ids)>0
FROM trading_deletion_requests r JOIN trading_raw_artifact_deletion_details d ON d.request_id=r.id
WHERE r.id=$1`, []any{requestID}, &sealed, &unresolved)
	if err != nil {
		return false, storageError(err)
	}
	if !sealed {
		return false, artifactdelete.ErrIntegrity
	}

	return unresolved, nil
}

func (s *Store) pendingRun(ctx context.Context, state executionState) (*artifactdelete.NormalizationTarget, error) {
	target := artifactdelete.NormalizationTarget{
		RequestID: state.lease.RequestID, Generation: state.lease.Generation,
	}
	var completeBinding bool
	var sessionID *int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT t.run_id::text, min(t.session_id), min(t.deletion_generation),
       bool_and((t.session_id=$2 AND t.current_deletion_generation=$3 AND t.deletion_generation>=0) IS TRUE)
         AND min(t.deletion_generation)=max(t.deletion_generation) AND count(t.verified_at)=0
         AND t.run_id<>'00000000-0000-0000-0000-000000000000'
FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1
GROUP BY t.run_id HAVING count(t.verified_at)<count(*) ORDER BY t.run_id LIMIT 1`,
		[]any{target.RequestID, state.sessionID, target.Generation},
		&target.RunID, &sessionID, &target.SourceGeneration, &completeBinding)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	if !completeBinding || sessionID == nil {
		return nil, artifactdelete.ErrIntegrity
	}

	target.SessionID = *sessionID
	return &target, nil
}

func earliest(first, second time.Time) time.Time {
	if first.Before(second) {
		return first
	}
	return second
}
