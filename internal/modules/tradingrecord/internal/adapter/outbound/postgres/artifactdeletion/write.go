package artifactdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) StoreNew(ctx context.Context, cmd artifactdelete.Command, target persistence.RawArtifactDeletionTarget, requestID int64) error {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return storageError(err)
	}

	runs, err := s.lockRuns(ctx, cmd, target)
	if err != nil {
		return err
	}

	var now time.Time
	err = s.scope.Scan(ctx, s.pool, `
WITH request_time AS (SELECT statement_timestamp() AS at)
INSERT INTO trading_deletion_requests(
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,count_snapshot_status,
    requested_at,revoked_at,updated_at,backup_purge_due_at,legacy_coverage_unknown)
SELECT $1,$2,'TRADING_SOURCE_ARTIFACT',$3,'RAW_ONLY','REQUESTED',$4,
    0,0,0,1,0,0,0,'REQUEST_TIME_SNAPSHOT',at,at,at,at+interval '720 hours',$5
FROM request_time RETURNING requested_at`,
		[]any{requestID, cmd.OwnerID, cmd.ArtifactID, target.Generation + 1,
			runs.needsRecovery || target.ObjectKey == nil || *target.ObjectKey == ""}, &now)
	if err != nil {
		return storageError(err)
	}

	if err := s.blockSource(ctx, cmd, target, requestID, now, runs.failSession); err != nil {
		return err
	}
	if err := s.captureWorkset(ctx, cmd, target, requestID, now, runs); err != nil {
		return err
	}

	return s.invalidateRuns(ctx, cmd, target, now, runs)
}

func (s *Store) blockSource(ctx context.Context, cmd artifactdelete.Command, target persistence.RawArtifactDeletionTarget, requestID int64, now time.Time, failSession bool) error {
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_import_sessions
SET deletion_generation=deletion_generation+1,version=version+1,updated_at=GREATEST(updated_at,$6),
    status=CASE WHEN status='VALIDATING' AND $7 THEN 'PROCESSING_FAILED' ELSE status END,
    failure_code=CASE WHEN status='VALIDATING' AND $7 THEN 'SOURCE_ARTIFACT_DELETED' ELSE failure_code END,
    failure_retryable=CASE WHEN status='VALIDATING' AND $7 THEN false ELSE failure_retryable END,
    failure_user_action=CASE WHEN status='VALIDATING' AND $7 THEN 'REUPLOAD_REQUIRED' ELSE failure_user_action END,
    failure_occurred_at=CASE WHEN status='VALIDATING' AND $7 THEN $6 ELSE failure_occurred_at END
WHERE id=$1 AND trading_book_id=$2 AND owner_member_id=$3 AND deletion_generation=$4 AND version=$5 AND NOT deletion_pending`,
		target.SessionID, target.BookID, cmd.OwnerID, target.Generation, target.SessionVersion, now, failSession)
	if err != nil {
		return storageError(err)
	}
	if updated != 1 {
		return artifactdelete.ErrConcurrent
	}

	updated, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_source_artifacts SET retention_status='DELETION_PENDING',version=version+1
WHERE id=$1 AND import_session_id=$2 AND version=$3
    AND object_key IS NOT DISTINCT FROM $4 AND retention_status IN ('ACTIVE','RETENTION_SCHEDULED')`,
		cmd.ArtifactID, target.SessionID, target.ArtifactVersion, target.ObjectKey)
	if err != nil {
		return storageError(err)
	}
	if updated != 1 {
		return artifactdelete.ErrConcurrent
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id)
VALUES ($1,'TRADING_SOURCE_ARTIFACT',$2,$3)`, cmd.OwnerID, cmd.ArtifactID, requestID)

	return storageError(err)
}

func (s *Store) captureWorkset(ctx context.Context, cmd artifactdelete.Command, target persistence.RawArtifactDeletionTarget, requestID int64, now time.Time, runs runInventory) error {
	_, err := s.scope.Exec(ctx, s.pool, `
WITH captured_session AS (
    INSERT INTO trading_deletion_session_tasks(request_id,session_id,book_id,account_id)
    VALUES ($1,$2,$3,$4)
)
INSERT INTO trading_deletion_object_tasks(request_id,artifact_id,object_key,session_id,artifact_role)
VALUES ($1,$5,$6,$2,$7)`, requestID, target.SessionID, target.BookID, target.AccountID, cmd.ArtifactID, target.ObjectKey, target.Role)
	if err != nil {
		return storageError(err)
	}

	if _, err := s.scope.Exec(ctx, s.pool, captureRuntime, requestID, runs.affected, target.Generation+1); err != nil {
		return storageError(err)
	}
	for _, query := range []string{captureDispatches, captureCopies} {
		if _, err := s.scope.Exec(ctx, s.pool, query, requestID, runs.affected); err != nil {
			return storageError(err)
		}
	}

	if err := s.captureDetails(ctx, cmd, target, requestID, runs.unresolved); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "INSERT INTO trading_deletion_worksets(request_id,captured_at) VALUES ($1,$2)", requestID, now); err != nil {
		return storageError(err)
	}
	sealed, err := s.scope.Exec(ctx, s.pool, sealNormalizationInventory, requestID, runs.affected)
	if err != nil {
		return storageError(err)
	}
	if sealed != 1 {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) captureDetails(ctx context.Context, cmd artifactdelete.Command, target persistence.RawArtifactDeletionTarget, requestID int64, unresolved []string) error {
	var storageID, key *string
	var owner, bookID, sessionID int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT storage_id::text,object_key,owner_member_id,trading_book_id,import_session_id
FROM trading_raw_upload_candidates WHERE artifact_id=$1 FOR UPDATE`,
		[]any{cmd.ArtifactID}, &storageID, &key, &owner, &bookID, &sessionID)
	switch {
	case err == nil && (owner != cmd.OwnerID || bookID != target.BookID || sessionID != target.SessionID):
		return artifactdelete.ErrIntegrity
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return storageError(err)
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_raw_artifact_deletion_details(request_id,artifact_version,unresolved_run_ids,candidate_storage_id,candidate_object_key)
VALUES ($1,$2,($3::text[])::uuid[],$4::text::uuid,$5)`, requestID, target.ArtifactVersion, unresolved, storageID, key)

	return storageError(err)
}

func (s *Store) invalidateRuns(ctx context.Context, cmd artifactdelete.Command, target persistence.RawArtifactDeletionTarget, now time.Time, runs runInventory) error {
	// Unresolved membership fences local progress too, but does not authorize a
	// remote purge. The retained unresolved Run IDs require reconciliation.
	fenced := append(runs.affected, runs.unresolved...)
	_, err := s.scope.Exec(ctx, s.pool, `
WITH owned_runs AS (
    SELECT id FROM trading_normalization_runs
    WHERE id=ANY(($1::text[])::uuid[]) AND import_session_id=$2 AND owner_member_id=$4 AND trading_book_id=$5
), obsolete_runs AS (
    UPDATE trading_normalization_runs r
    SET status='OBSOLETE',last_failure_code='SOURCE_ARTIFACT_DELETED',
        updated_at=GREATEST(updated_at,$6),completed_at=$6,version=version+1
    WHERE r.id IN (SELECT id FROM owned_runs)
      AND r.status IN ('DISPATCH_PENDING','SUBMITTED','RUNNING','RESULT_READY','PUBLISHING','RETRY_WAIT')
), obsolete_dispatches AS (
    UPDATE trading_normalization_dispatches d
    SET status='OBSOLETE',lease_owner=NULL,lease_expires_at=NULL,updated_at=GREATEST(updated_at,$6)
    WHERE d.run_id IN (SELECT id FROM owned_runs) AND d.status IN ('PENDING','SUBMITTED','RESULT_READY')
)
DELETE FROM trading_artifact_read_grants g
WHERE g.artifact_id=$3 OR (g.session_id=$2 AND EXISTS (
    SELECT 1 FROM trading_normalization_dispatches d
    JOIN owned_runs r ON r.id=d.run_id WHERE d.id=g.logical_job_id
))`, fenced, target.SessionID, cmd.ArtifactID, cmd.OwnerID, target.BookID, now)

	return storageError(err)
}
