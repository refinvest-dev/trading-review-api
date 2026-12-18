package normalization

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	_ persistence.PollQueue = (*Polls)(nil)
	_ persistence.PollStore = (*DispatchStore)(nil)
)

// Polls claims submitted dispatches on the pool. Polling continues while the transition control is paused.
type Polls struct{ pool *pgxpool.Pool }

func NewPolls(pool *pgxpool.Pool) *Polls { return &Polls{pool: pool} }

// NewPollStore binds the store of a claimed SUBMITTED dispatch to one transaction.
func NewPollStore(pool *pgxpool.Pool, scope *database.Scope) *DispatchStore {
	return &DispatchStore{pool: pool, scope: scope, stage: polling}
}

func (p *Polls) ClaimSubmitted(ctx context.Context, owner string, now, until time.Time) (persistence.ClaimedPoll, bool, error) {
	var c persistence.ClaimedPoll
	err := p.pool.QueryRow(ctx, `
WITH due AS (
  SELECT id FROM trading_normalization_dispatches
  WHERE status='SUBMITTED' AND next_attempt_at<=$1 AND (lease_expires_at IS NULL OR lease_expires_at<=$1)
  ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE trading_normalization_dispatches d
SET lease_owner=$2::uuid,lease_expires_at=$3,attempt_count=d.attempt_count+1,updated_at=$1
FROM due, trading_normalization_runs r
WHERE d.id=due.id AND r.id=d.run_id
RETURNING d.id::text,d.compute_key,d.attempt_count,d.result_schema_version,d.result_hash_specification_version,
  r.result_schema_version,r.result_hash_specification_version,r.id::text,r.attempt_token::text,
  r.owner_member_id,r.trading_book_id,r.import_session_id,r.deletion_generation,r.input_fingerprint,
  r.input_json::text,COALESCE(r.input_identity_json::text,''),r.instrument_terms_json::text,
  r.retry_policy_json::text,r.created_at,
  COALESCE(r.compute_job_id,''),r.logical_key,r.current_attempt,d.poll_failure_count,
  COALESCE((SELECT a.attempt_token::text FROM trading_normalization_attempts a
            WHERE a.run_id=r.id AND a.attempt_number=r.current_attempt-1),'')`,
		now, owner, until,
	).Scan(&c.DispatchID, &c.ComputeKey, &c.AttemptCount, &c.DispatchPin.SchemaVersion, &c.DispatchPin.HashSpecificationVersion,
		&c.RunPin.SchemaVersion, &c.RunPin.HashSpecificationVersion, &c.RunID, &c.AttemptToken,
		&c.OwnerID, &c.BookID, &c.SessionID, &c.Generation, &c.InputFingerprint,
		&c.InputJSON, &c.IdentityJSON, &c.InstrumentTermsJSON,
		&c.RetryPolicyJSON, &c.RunCreatedAt,
		&c.JobID, &c.LogicalKey, &c.CurrentAttempt, &c.PollFailureCount,
		&c.PreviousAttemptToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ClaimedPoll{}, false, nil
	}
	if err != nil {
		return persistence.ClaimedPoll{}, false, err
	}
	c.LeaseOwner = owner
	return c, true, nil
}

func (s *DispatchStore) KeepPolling(ctx context.Context, c persistence.ClaimedPoll, next, now time.Time) (bool, error) {
	return s.changeDispatch(ctx, c.ClaimedDispatch, now, `next_attempt_at=$4,poll_failure_count=0`, next)
}

func (s *DispatchStore) RecordPollFailure(ctx context.Context, c persistence.ClaimedPoll, code string, next, now time.Time) (bool, error) {
	return s.changeDispatch(ctx, c.ClaimedDispatch, now,
		`next_attempt_at=$4,poll_failure_count=poll_failure_count+1,last_failure_code=$5`, next, code)
}

func (s *DispatchStore) MarkResultReady(ctx context.Context, c persistence.ClaimedPoll, now time.Time) (bool, error) {
	changed, err := s.changeDispatch(ctx, c.ClaimedDispatch, now, `status='RESULT_READY',last_failure_code=NULL`)
	if err != nil || !changed {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_normalization_runs SET status='RESULT_READY',updated_at=$2,version=version+1
WHERE id=$1::uuid`, c.RunID, now); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "RESULT_READY", nil, now)
}

// AdvanceAttempt keeps the claim, so the update it prepares is still recorded under the same lease.
func (s *DispatchStore) AdvanceAttempt(ctx context.Context, c persistence.ClaimedPoll, token string, now time.Time) (bool, error) {
	rows, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_normalization_runs r SET current_attempt=current_attempt+1,attempt_token=$3::uuid,updated_at=$4,
  version=version+1
WHERE r.id=$1::uuid AND r.attempt_token=$2::uuid AND EXISTS (
  SELECT 1 FROM trading_normalization_dispatches d
  WHERE d.id=$5::uuid AND d.run_id=r.id AND d.status='SUBMITTED' AND d.lease_owner=$6::uuid AND d.lease_expires_at>$4)`,
		c.RunID, c.AttemptToken, token, now, c.DispatchID, c.LeaseOwner)
	if err != nil || rows != 1 {
		return false, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_attempts SET completed_at=$3,
result_category='RETRY_WAIT' WHERE run_id=$1::uuid AND attempt_token=$2::uuid AND completed_at IS NULL`,
		c.RunID, c.AttemptToken, now); err != nil {
		return false, err
	}
	if err := s.openAttempt(ctx, c.RunID, now); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "GRANT_RETRY_ATTEMPT", nil, now)
}

// openAttempt records the Run's current attempt with the job it belongs to, if any.
func (s *DispatchStore) openAttempt(ctx context.Context, run string, now time.Time) error {
	return s.exactlyOne(ctx, `
INSERT INTO trading_normalization_attempts(run_id,attempt_number,attempt_token,started_at,compute_job_id)
SELECT id,current_attempt,attempt_token,$2,compute_job_id FROM trading_normalization_runs WHERE id=$1::uuid`, run, now)
}

func (s *DispatchStore) RetryJob(ctx context.Context, c persistence.ClaimedPoll, retry persistence.JobRetry, now time.Time) (bool, error) {
	// The failed dispatch ends first: a Run has at most one open dispatch.
	changed, err := s.changeDispatch(ctx, c.ClaimedDispatch, now, `status='TERMINAL_FAILURE',last_failure_code=$4`, retry.Code)
	if err != nil || !changed {
		return false, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_attempts SET completed_at=$2,
result_category='RETRY_WAIT',safe_failure_code=$3 WHERE run_id=$1::uuid AND completed_at IS NULL`,
		c.RunID, now, retry.Code); err != nil {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_normalization_runs SET status='DISPATCH_PENDING',
current_attempt=current_attempt+1,attempt_token=$2::uuid,compute_job_id=NULL,last_failure_code=$3,next_attempt_at=$4,
updated_at=$5,version=version+1 WHERE id=$1::uuid`,
		c.RunID, retry.AttemptToken, retry.Code, retry.NextAttemptAt, now); err != nil {
		return false, err
	}
	if err := s.openAttempt(ctx, c.RunID, now); err != nil {
		return false, err
	}
	if err := s.exactlyOne(ctx, `
INSERT INTO trading_normalization_dispatches
 (id,run_id,retry_of_dispatch_id,compute_key,status,attempt_count,next_attempt_at,created_at,updated_at,
  result_schema_version,result_hash_specification_version)
VALUES ($1::uuid,$2::uuid,$3::uuid,$4,'PENDING',0,$5,$6,$6,$7,$8)`,
		retry.DispatchID, c.RunID, c.DispatchID, retry.ComputeKey, retry.NextAttemptAt, now,
		c.RunPin.SchemaVersion, c.RunPin.HashSpecificationVersion); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "COMPUTE_JOB_RETRY", retry.Code, now)
}

// MarkRejected restarts the raw retention of a rejected import. An already expired file is never revived.
func (s *DispatchStore) MarkRejected(ctx context.Context, c persistence.ClaimedDispatch, code string, now time.Time) (bool, error) {
	changed, err := s.finish(ctx, c, "TERMINAL_FAILURE", code, now)
	if err != nil || !changed {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_import_sessions SET status='REJECTED',failure_code=$3,
failure_retryable=false,failure_user_action='NONE',failure_occurred_at=$4,rejected_at=$4,
updated_at=GREATEST(updated_at,$4),version=version+1
WHERE id=$1 AND active_normalization_run_id=$2::uuid AND status='VALIDATING' AND NOT deletion_pending`,
		c.SessionID, c.RunID, code, now); err != nil {
		return false, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_source_artifacts a SET raw_expires_at=$3,version=a.version+1
FROM trading_import_sessions s
WHERE s.id=$1 AND a.import_session_id=s.id AND s.retention_policy='TRADING_RETENTION_V1'
  AND a.retention_status='ACTIVE' AND a.deleted_at IS NULL AND a.object_key IS NOT NULL AND a.raw_expires_at>$2`,
		c.SessionID, now, now.Add(domain.RejectedRawRetention)); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "SOURCE_REJECTED", code, now)
}
