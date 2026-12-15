package artifactdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

const objectsCheckpoint = "RAW_OBJECTS"

// BeginPrimaryPurge leaves the cancellation phase once both earlier components
// are proven. Raw-only has no primary rows, so this phase records no checkpoint.
func (s *Store) BeginPrimaryPurge(ctx context.Context, offered artifactdelete.Lease) (artifactdelete.Lease, error) {
	return s.advance(ctx, offered, artifactdelete.PhaseCancellingJobs, artifactdelete.PhasePurgingPrimary, true)
}

// BeginObjectPurge enters the object phase after rechecking the retained source.
func (s *Store) BeginObjectPurge(ctx context.Context, offered artifactdelete.Lease) (artifactdelete.Lease, error) {
	return s.advance(ctx, offered, artifactdelete.PhasePurgingPrimary, artifactdelete.PhasePurgingObjects, false)
}

func (s *Store) advance(ctx context.Context, offered artifactdelete.Lease, from, to string, needsEvidence bool) (artifactdelete.Lease, error) {
	if offered.Phase != from {
		return artifactdelete.Lease{}, artifactdelete.ErrInvalidArgument
	}
	state, err := s.lockExecution(ctx, offered)
	if err != nil {
		return artifactdelete.Lease{}, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.Lease{}, err
	}

	current := state.lease
	if current.Phase == to && current.Version == offered.Version+1 {
		// The original token can recover a committed transition after a lost reply.
		return current, nil
	}
	if current.Phase != from || current.Version != offered.Version {
		return artifactdelete.Lease{}, artifactdelete.ErrLeaseLost
	}
	unresolved, err := s.verifyNormalizationInventory(ctx, current.RequestID)
	if err != nil {
		return artifactdelete.Lease{}, err
	}
	if unresolved {
		return artifactdelete.Lease{}, artifactdelete.ErrIntegrity
	}
	if needsEvidence {
		err = s.requireCheckpoints(ctx, current.RequestID, computeCheckpoint, copiesCheckpoint)
	} else {
		err = s.requireRetainedSource(ctx, current)
	}
	if err != nil {
		return artifactdelete.Lease{}, err
	}

	err = s.scope.Scan(ctx, s.pool, advanceRawPhase, append(leaseArguments(current), to), &current.Version, &current.Phase)
	if err != nil {
		return artifactdelete.Lease{}, s.writeExecutionError(ctx, state, err)
	}

	return current, nil
}

func (s *Store) requireCheckpoints(ctx context.Context, requestID int64, components ...string) error {
	var valid bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT count(*)=cardinality($2::text[]) AND bool_and(isfinite(c.verified_at)
       AND c.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,statement_timestamp()))
FROM trading_deletion_requests r JOIN trading_deletion_checkpoints c ON c.request_id=r.id
WHERE r.id=$1 AND c.component=ANY($2::text[])`, []any{requestID, components}, &valid)
	if err != nil {
		return storageError(err)
	}
	if !valid {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) requireRetainedSource(ctx context.Context, lease artifactdelete.Lease) error {
	var retained bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_object_tasks o
    JOIN trading_source_artifacts a ON a.id=o.artifact_id AND a.import_session_id=o.session_id
        AND a.artifact_role=o.artifact_role AND a.object_key IS NOT DISTINCT FROM o.object_key
        AND a.retention_status='DELETION_PENDING'
    WHERE o.request_id=$1 AND o.artifact_id=$2)`, []any{lease.RequestID, lease.ArtifactID}, &retained)
	if err != nil {
		return storageError(err)
	}
	if !retained {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) PlanRawObject(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.RawObjectPlan, error) {
	state, unresolved, err := s.lockObjects(ctx, lease)
	if err != nil {
		return artifactdelete.RawObjectPlan{}, err
	}
	target, err := s.nextObject(ctx, state)
	if err != nil {
		return artifactdelete.RawObjectPlan{}, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.RawObjectPlan{}, err
	}

	return artifactdelete.RawObjectPlan{
		Target: target, ExecuteBefore: earliest(state.lease.ExpiresAt, state.deadline), Unresolved: unresolved,
	}, nil
}

func (s *Store) FinishRawObject(ctx context.Context, lease artifactdelete.Lease, target artifactdelete.RawObjectTarget, result artifactdelete.CopyResult) error {
	if lease.Version == math.MaxInt64 || (result != artifactdelete.CopyAbsent && result != artifactdelete.CopyPending) {
		return artifactdelete.ErrIntegrity
	}
	state, unresolved, err := s.lockObjects(ctx, lease)
	if err != nil {
		return err
	}
	current, err := s.nextObject(ctx, state)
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
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_object_tasks SET verified_at=$3
WHERE request_id=$1 AND artifact_id=$2 AND verified_at IS NULL`, lease.RequestID, target.ArtifactID, checkedAt)
	if err != nil {
		return storageError(err)
	}
	if updated != 1 {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

// VerifyRawObjects records only the original-object component. Key and grant
// removal and the terminal state are separate evidence and are not written here.
func (s *Store) VerifyRawObjects(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CheckpointResult, error) {
	state, unresolved, err := s.lockObjects(ctx, lease)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}

	var pending, invalid, invalidCheckpoint, incomplete bool
	var lastProof, checkpoint *time.Time
	err = s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_object_tasks o WHERE o.request_id=r.id AND o.verified_at IS NULL),
       EXISTS (SELECT 1 FROM trading_deletion_object_tasks o WHERE o.request_id=r.id AND o.verified_at IS NOT NULL
           AND (o.verified_at<r.requested_at OR o.verified_at>r.updated_at OR NOT isfinite(o.verified_at))),
       (SELECT max(o.verified_at) FROM trading_deletion_object_tasks o WHERE o.request_id=r.id),
       (SELECT c.verified_at FROM trading_deletion_checkpoints c WHERE c.request_id=r.id AND c.component=$2),
       EXISTS (SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id AND c.component=$2
           AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at OR NOT isfinite(c.verified_at))),
       (SELECT count(*) FROM trading_deletion_object_tasks o WHERE o.request_id=r.id)<>r.artifact_count
FROM trading_deletion_requests r WHERE r.id=$1`,
		[]any{lease.RequestID, objectsCheckpoint}, &pending, &invalid, &lastProof, &checkpoint, &invalidCheckpoint, &incomplete)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}
	if invalid || invalidCheckpoint || incomplete ||
		(checkpoint != nil && (pending || unresolved || (lastProof != nil && checkpoint.Before(*lastProof)))) {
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
		lease.RequestID, objectsCheckpoint, at)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}

	return artifactdelete.CheckpointRecorded, nil
}

func (s *Store) lockObjects(ctx context.Context, lease artifactdelete.Lease) (executionState, bool, error) {
	if lease.Phase != artifactdelete.PhasePurgingObjects {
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
	if err := s.requireCheckpoints(ctx, lease.RequestID, computeCheckpoint, copiesCheckpoint); err != nil {
		return executionState{}, false, err
	}

	return state, unresolved, nil
}

// An unclaimed locator is retained only by this Artifact row, which waits in
// DELETION_PENDING. Any other row, candidate or task using it blocks deletion.
func (s *Store) nextObject(ctx context.Context, state executionState) (*artifactdelete.RawObjectTarget, error) {
	var target artifactdelete.RawObjectTarget
	var valid bool
	err := s.scope.Scan(ctx, s.pool, nextRawObject, []any{state.lease.RequestID},
		&target.ArtifactID, &target.SessionID, &target.Role, &target.ObjectKey, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	if !valid {
		return nil, nil
	}

	return &target, nil
}
