package artifactdeletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

const keysCheckpoint = "RAW_KEYS"

type objectEvidence struct {
	tasksVerified bool
	taskCount     int64
	artifactCount int64
	lastProof     *time.Time
	objectsAt     *time.Time
	keysAt        *time.Time
	sourceClear   bool
	sourcePending bool
	claimed       bool
}

// VerifyRawKeys removes the live key access of the adopted original after its
// absence is proven. The Artifact row stays as the original's metadata. The
// DELETED transition, grant removal and checkpoint commit with the lease release.
func (s *Store) VerifyRawKeys(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CheckpointResult, error) {
	state, unresolved, err := s.lockObjects(ctx, lease)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}
	evidence, err := s.readObjectEvidence(ctx, lease)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.CheckpointPending, err
	}

	if evidence.keysAt != nil {
		if evidence.objectsAt == nil || !evidence.sourceClear || evidence.claimed ||
			!evidence.tasksVerified || evidence.keysAt.Before(*evidence.objectsAt) {
			return artifactdelete.CheckpointPending, artifactdelete.ErrIntegrity
		}
		return artifactdelete.CheckpointAlreadyRecorded, nil
	}
	if unresolved || evidence.objectsAt == nil || !evidence.tasksVerified || evidence.claimed || !evidence.sourcePending {
		return artifactdelete.CheckpointPending, nil
	}
	if evidence.taskCount != evidence.artifactCount || (evidence.lastProof != nil && evidence.objectsAt.Before(*evidence.lastProof)) {
		return artifactdelete.CheckpointPending, artifactdelete.ErrIntegrity
	}

	at, _, err := s.yieldExecution(ctx, state, 0, false)
	if err != nil {
		return artifactdelete.CheckpointPending, err
	}
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_source_artifacts a
SET retention_status='DELETED',object_key=NULL,wrapped_dek=NULL,key_version=NULL,filename=NULL,
    deleted_at=$3,deletion_failure=NULL,version=a.version+1
FROM trading_deletion_object_tasks o
WHERE o.request_id=$1 AND a.id=o.artifact_id AND a.id=$2 AND a.import_session_id=o.session_id
  AND a.object_key=o.object_key AND a.retention_status='DELETION_PENDING'`,
		lease.RequestID, lease.ArtifactID, at)
	if err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}
	if updated != 1 {
		return artifactdelete.CheckpointPending, artifactdelete.ErrIntegrity
	}
	if _, err := s.scope.Exec(ctx, s.pool, `DELETE FROM trading_artifact_read_grants WHERE artifact_id=$1`, lease.ArtifactID); err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}
	if _, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,$2,$3)`,
		lease.RequestID, keysCheckpoint, at); err != nil {
		return artifactdelete.CheckpointPending, storageError(err)
	}

	return artifactdelete.CheckpointRecorded, nil
}

// Complete finishes only after all four components and the retained terminal
// row are proven again. It reports false while evidence is still missing.
func (s *Store) Complete(ctx context.Context, lease artifactdelete.Lease) (bool, error) {
	state, unresolved, err := s.lockObjects(ctx, lease)
	if err != nil {
		return false, err
	}
	evidence, err := s.readObjectEvidence(ctx, lease)
	if err != nil {
		return false, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return false, err
	}

	if evidence.objectsAt == nil || evidence.keysAt == nil {
		if evidence.objectsAt == nil && evidence.keysAt != nil {
			return false, artifactdelete.ErrIntegrity
		}
		return false, nil
	}
	if unresolved || !evidence.sourceClear || evidence.claimed || !evidence.tasksVerified ||
		evidence.taskCount != evidence.artifactCount || evidence.keysAt.Before(*evidence.objectsAt) ||
		(evidence.lastProof != nil && evidence.objectsAt.Before(*evidence.lastProof)) {
		return false, artifactdelete.ErrIntegrity
	}

	err = s.scope.Scan(ctx, s.pool, completeRawArtifactDeletion, leaseArguments(state.lease), new(time.Time))
	if err != nil {
		return false, s.writeExecutionError(ctx, state, err)
	}

	return true, nil
}

func (s *Store) readObjectEvidence(ctx context.Context, lease artifactdelete.Lease) (objectEvidence, error) {
	var evidence objectEvidence
	err := s.scope.Scan(ctx, s.pool, rawObjectEvidence, []any{lease.RequestID, lease.ArtifactID},
		&evidence.tasksVerified, &evidence.taskCount, &evidence.artifactCount, &evidence.lastProof,
		&evidence.objectsAt, &evidence.keysAt, &evidence.sourceClear, &evidence.sourcePending, &evidence.claimed)
	if err != nil {
		return objectEvidence{}, storageError(err)
	}

	return evidence, nil
}
