package sessiondeletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"
)

// StoreNew saves the request, blocks the Session and fixes its workset.
func (s *Store) StoreNew(ctx context.Context, cmd sessiondelete.Command, target sessiondelete.Target, requestID int64, counts sessiondelete.RelatedCounts) error {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return storageError(err)
	}

	artifacts, requestedAt, err := s.insertRequest(ctx, cmd, target, requestID, counts)
	if err != nil {
		return err
	}
	if err := s.blockSession(ctx, cmd, target, requestID, requestedAt); err != nil {
		return err
	}
	if err := s.captureWorkset(ctx, target, requestID, artifacts, requestedAt); err != nil {
		return err
	}

	return s.invalidateRuns(ctx, cmd, target, requestedAt)
}

func (s *Store) insertRequest(ctx context.Context, cmd sessiondelete.Command, target sessiondelete.Target, requestID int64, counts sessiondelete.RelatedCounts) (int64, time.Time, error) {
	var artifacts int64
	var requestedAt time.Time
	err := s.scope.Scan(ctx, s.pool, `
WITH request_time AS (SELECT statement_timestamp() AS at)
INSERT INTO trading_deletion_requests(
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,count_snapshot_status,
    requested_at,revoked_at,updated_at,backup_purge_due_at)
SELECT $1,$2,'TRADING_IMPORT_SESSION',$3,'IMPORT_SESSION_SUBTREE','REQUESTED',$4,
    0,0,1,(SELECT count(*) FROM trading_source_artifacts WHERE import_session_id=$3),$5,
    $6,$7,'REQUEST_TIME_SNAPSHOT',at,at,at,at+interval '720 hours'
FROM request_time RETURNING artifact_count,requested_at`,
		[]any{requestID, cmd.OwnerID, target.SessionID, target.Generation + 1, len(target.RevisionIDs),
			counts.AnalysisRuns, counts.ReprocessingRuns},
		&artifacts, &requestedAt)

	return artifacts, requestedAt, storageError(err)
}

// The Session keeps its status and failure fields. Its deletion flag and
// generation are what stop uploads, validation and publication.
func (s *Store) blockSession(ctx context.Context, cmd sessiondelete.Command, target sessiondelete.Target, requestID int64, at time.Time) error {
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_import_sessions
SET deletion_pending=true,deletion_generation=deletion_generation+1,version=version+1,
    updated_at=GREATEST(updated_at,$6)
WHERE id=$1 AND trading_book_id=$2 AND owner_member_id=$3 AND deletion_generation=$4 AND version=$5
    AND NOT deletion_pending`,
		target.SessionID, target.BookID, cmd.OwnerID, target.Generation, target.Version, at)
	if err != nil {
		return storageError(err)
	}
	if updated != 1 {
		return sessiondelete.ErrConcurrent
	}

	// Other retention states already deny access and keep their own history.
	if _, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_source_artifacts SET retention_status='DELETION_PENDING',version=version+1
WHERE import_session_id=$1 AND retention_status IN ('ACTIVE','RETENTION_SCHEDULED')`, target.SessionID); err != nil {
		return storageError(err)
	}

	_, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id)
VALUES ($1,'TRADING_IMPORT_SESSION',$2,$3)`, cmd.OwnerID, target.SessionID, requestID)

	return storageError(err)
}

func (s *Store) captureWorkset(ctx context.Context, target sessiondelete.Target, requestID, artifacts int64, requestedAt time.Time) error {
	var captured, revisions int64
	err := s.scope.Scan(ctx, s.pool, captureRows,
		[]any{requestID, target.SessionID, target.BookID, target.AccountID, target.RevisionIDs},
		&captured, &revisions)
	if err != nil {
		return storageError(err)
	}
	if captured != artifacts || revisions != int64(len(target.RevisionIDs)) {
		return sessiondelete.ErrIntegrity
	}

	return storageError(deletionworkset.Save(ctx, s.pool, s.scope, requestID, requestedAt))
}

const captureRows = `
WITH captured_session AS (
    INSERT INTO trading_deletion_session_tasks(request_id,session_id,book_id,account_id)
    VALUES ($1,$2,$3,$4)
), artifacts AS (
    INSERT INTO trading_deletion_object_tasks(request_id,artifact_id,object_key,session_id,artifact_role,verified_at)
    SELECT $1,a.id,a.object_key,a.import_session_id,a.artifact_role,` + deletionworkset.RawVerifiedAtAdmission + `
    FROM trading_source_artifacts a JOIN trading_deletion_requests q ON q.id=$1
    WHERE a.import_session_id=$2
    RETURNING artifact_id
), revisions AS (
    INSERT INTO trading_deletion_revision_tasks(request_id,revision_id)
    SELECT $1,id FROM unnest(($5::text[])::uuid[]) AS v(id)
    RETURNING revision_id
)
SELECT (SELECT count(*) FROM artifacts),(SELECT count(*) FROM revisions)`

// invalidateRuns stops local progress. Compute absence is the Worker's proof,
// and each Run keeps the generation it was created with.
func (s *Store) invalidateRuns(ctx context.Context, cmd sessiondelete.Command, target sessiondelete.Target, at time.Time) error {
	_, err := s.scope.Exec(ctx, s.pool, `
WITH owned_runs AS (
    SELECT id FROM trading_normalization_runs
    WHERE import_session_id=$1 AND owner_member_id=$2 AND trading_book_id=$3
), obsolete_runs AS (
    UPDATE trading_normalization_runs r
    SET status='OBSOLETE',updated_at=GREATEST(updated_at,$4),completed_at=$4,version=version+1
    WHERE r.id IN (SELECT id FROM owned_runs)
      AND r.status IN ('DISPATCH_PENDING','SUBMITTED','RUNNING','RESULT_READY','PUBLISHING','RETRY_WAIT')
), obsolete_dispatches AS (
    UPDATE trading_normalization_dispatches d
    SET status='OBSOLETE',lease_owner=NULL,lease_expires_at=NULL,updated_at=GREATEST(updated_at,$4)
    WHERE d.run_id IN (SELECT id FROM owned_runs) AND d.status IN ('PENDING','SUBMITTED','RESULT_READY')
)
DELETE FROM trading_artifact_read_grants WHERE session_id=$1`,
		target.SessionID, cmd.OwnerID, target.BookID, at)

	return storageError(err)
}
