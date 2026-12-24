// Package postgres claims confirmed Analysis Dispatches and stores what following their jobs finds.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/postgres/runrow"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	_ port.Store = (*Store)(nil)
	_ port.Queue = (*Queue)(nil)

	errChanged = errors.New("analysis dispatch or run changed under its lock")
)

const claimQuery = `
WITH due AS (
  SELECT run_id FROM trading_analysis_dispatches
  WHERE status='SUBMITTED' AND next_attempt_at<=clock_timestamp()
    AND (lease_until IS NULL OR lease_until<=clock_timestamp())
  ORDER BY next_attempt_at,run_id
  FOR UPDATE SKIP LOCKED LIMIT 1
)
UPDATE trading_analysis_dispatches d
SET claim_epoch=d.claim_epoch+1,lease_nonce=$1::uuid,
  lease_until=clock_timestamp()+make_interval(secs=>$2),version=d.version+1,updated_at=clock_timestamp()
FROM due WHERE d.run_id=due.run_id
RETURNING d.run_id,d.claim_epoch,d.version`

// A cancellation is of a Run that is closed, so nothing else of it is written and no parent is locked.
const claimCancellationQuery = `
WITH due AS (
  SELECT run_id FROM trading_analysis_dispatches
  WHERE status='TERMINAL_FAILURE' AND cancel_next_at<=clock_timestamp() AND cancel_attempts<$3 AND job_id IS NOT NULL
    AND (lease_until IS NULL OR lease_until<=clock_timestamp())
  ORDER BY cancel_next_at,run_id
  FOR UPDATE SKIP LOCKED LIMIT 1
)
UPDATE trading_analysis_dispatches d
SET claim_epoch=d.claim_epoch+1,lease_nonce=$1::uuid,
  lease_until=clock_timestamp()+make_interval(secs=>$2),version=d.version+1,updated_at=clock_timestamp(),
  cancel_attempts=d.cancel_attempts+1
FROM due WHERE d.run_id=due.run_id
RETURNING d.run_id,d.claim_epoch,d.version,d.job_id,d.cancel_attempts`

const finishCancellationQuery = `
UPDATE trading_analysis_dispatches SET lease_nonce=NULL,lease_until=NULL,version=version+1,
  updated_at=clock_timestamp(),
  cancel_next_at=CASE WHEN $5 THEN clock_timestamp()+make_interval(secs=>$6) END
WHERE run_id=$1 AND status='TERMINAL_FAILURE' AND claim_epoch=$2 AND lease_nonce=$3::uuid AND version=$4
  AND lease_until>clock_timestamp()`

// Queue claims outside any caller transaction: one statement takes the lease.
type Queue struct{ pool *pgxpool.Pool }

func NewQueue(pool *pgxpool.Pool) *Queue { return &Queue{pool: pool} }

func (q *Queue) Claim(ctx context.Context, nonce string, lease time.Duration) (port.Claim, bool, error) {
	claim := port.Claim{Nonce: nonce}
	err := q.pool.QueryRow(ctx, claimQuery, nonce, lease.Seconds()).Scan(&claim.RunID, &claim.Epoch, &claim.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Claim{}, false, nil
	}
	if err != nil {
		return port.Claim{}, false, err
	}

	return claim, true, nil
}

func (q *Queue) ClaimCancellation(ctx context.Context, nonce string, lease time.Duration, limit int) (
	port.Cancellation, bool, error,
) {
	claim := port.Cancellation{Claim: port.Claim{Nonce: nonce}}
	err := q.pool.QueryRow(ctx, claimCancellationQuery, nonce, lease.Seconds(), limit).
		Scan(&claim.RunID, &claim.Epoch, &claim.Version, &claim.JobID, &claim.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Cancellation{}, false, nil
	}
	if err != nil {
		return port.Cancellation{}, false, err
	}

	return claim, true, nil
}

// FinishCancellation writes nothing for a claim that is no longer current.
func (q *Queue) FinishCancellation(ctx context.Context, claim port.Claim, again bool, delay time.Duration) error {
	_, err := q.pool.Exec(ctx, finishCancellationQuery,
		claim.RunID, claim.Epoch, claim.Nonce, claim.Version, again, delay.Seconds())

	return err
}

// CountHeld reads the held Dispatches without locking them.
func (q *Queue) CountHeld(ctx context.Context) (int, error) {
	var held int
	err := q.pool.QueryRow(ctx, `SELECT count(*) FROM trading_analysis_dispatches WHERE status=$1`,
		port.PhaseHeld).Scan(&held)

	return held, err
}

// Store uses one transaction. Database failures are returned as they are, so the transaction owner can
// classify them.
type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) Now(ctx context.Context) (time.Time, error) {
	var now time.Time
	err := s.scope.Scan(ctx, s.pool, `SELECT clock_timestamp()`, nil, &now)

	return now.UTC(), err
}

func (s *Store) LoadRun(ctx context.Context, runID int64) (domain.Run, bool, error) {
	return s.run(ctx, `id=$1`, runID)
}

func (s *Store) LockRun(ctx context.Context, runID int64) (domain.Run, bool, error) {
	return s.run(ctx, `id=$1 FOR UPDATE`, runID)
}

func (s *Store) run(ctx context.Context, where string, runID int64) (domain.Run, bool, error) {
	run, err := runrow.Scan(func(destinations ...any) error {
		return s.scope.Scan(ctx, s.pool, `SELECT `+runrow.Columns+` FROM trading_analysis_runs WHERE `+where,
			[]any{runID}, destinations...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Run{}, false, nil
	}

	return run, err == nil, err
}

func (s *Store) LockDispatch(ctx context.Context, runID int64) (port.Dispatch, bool, error) {
	d := port.Dispatch{RunID: runID}
	var nonce, jobID, retryPolicy, issuing, confirmed, failure, payload, resultHash pgtype.Text
	var until, cutoff, polled, cancelNext, sent, grantExpires *time.Time
	var maxPayload, grantRevision, expectedRevision pgtype.Int8
	var attempt pgtype.Int4
	err := s.scope.Scan(ctx, s.pool, `
SELECT status,claim_epoch,lease_nonce::text,lease_until,version,next_attempt_at,
  job_id,retry_policy_version,max_payload_bytes,attempt_token,
  compute_attempt_token,job_attempt,grant_revision,retry_cutoff_at,update_expected_revision,
  poll_failures,last_polled_at,last_failure_code,terminal_payload_id,terminal_result_hash,cancel_next_at,
  create_started_at,grant_expires_at
FROM trading_analysis_dispatches WHERE run_id=$1 FOR UPDATE`, []any{runID},
		&d.Phase, &d.ClaimEpoch, &nonce, &until, &d.Version, &d.NextAttemptAt,
		&jobID, &retryPolicy, &maxPayload, &issuing,
		&confirmed, &attempt, &grantRevision, &cutoff, &expectedRevision,
		&d.PollFailures, &polled, &failure, &payload, &resultHash, &cancelNext, &sent, &grantExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Dispatch{}, false, nil
	}
	if err != nil {
		return port.Dispatch{}, false, err
	}

	d.LeaseNonce, d.LastFailureCode = nonce.String, failure.String
	d.JobID, d.RetryPolicyVersion, d.MaxPayloadBytes = jobID.String, retryPolicy.String, maxPayload.Int64
	d.IssuingToken, d.ConfirmedToken = issuing.String, confirmed.String
	d.Attempt, d.GrantRevision = int(attempt.Int32), grantRevision.Int64
	d.PayloadID, d.ResultHash = payload.String, resultHash.String
	d.LeaseUntil, d.RetryCutoffAt = moment(until), moment(cutoff)
	d.LastPolledAt, d.CancelNextAt = moment(polled), moment(cancelNext)
	d.SentAt, d.GrantExpiresAt = moment(sent), moment(grantExpires)
	if expectedRevision.Valid {
		d.UpdateExpectedRevision = &expectedRevision.Int64
	}

	return d, true, nil
}

func (s *Store) LoadInputHash(ctx context.Context, runID int64) (string, bool, error) {
	var hash string
	err := s.scope.Scan(ctx, s.pool, `SELECT analysis_input_hash FROM trading_analysis_input_bindings WHERE run_id=$1`,
		[]any{runID}, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}

	return hash, err == nil, err
}

func (s *Store) SaveDispatch(ctx context.Context, d port.Dispatch, at time.Time) error {
	var expected pgtype.Int8
	if d.UpdateExpectedRevision != nil {
		expected = pgtype.Int8{Int64: *d.UpdateExpectedRevision, Valid: true}
	}

	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_analysis_dispatches SET
  status=$2,lease_nonce=$3::uuid,lease_until=$4,version=$5,next_attempt_at=$6,updated_at=$7,
  compute_attempt_token=$8,job_attempt=$9,grant_revision=$10,retry_cutoff_at=$11,update_expected_revision=$12,
  poll_failures=$13,last_polled_at=$14,last_failure_code=$15,terminal_payload_id=$16,terminal_result_hash=$17,
  cancel_next_at=$18,attempt_token=$19,grant_expires_at=$20
WHERE run_id=$1 AND version=$5-1`,
		d.RunID, d.Phase, text(d.LeaseNonce), instant(d.LeaseUntil), d.Version, d.NextAttemptAt, at,
		text(d.ConfirmedToken), d.Attempt, d.GrantRevision, instant(d.RetryCutoffAt), expected,
		d.PollFailures, instant(d.LastPolledAt), text(d.LastFailureCode), text(d.PayloadID), text(d.ResultHash),
		instant(d.CancelNextAt), text(d.IssuingToken), instant(d.GrantExpiresAt))
	if err != nil {
		return err
	}
	if count != 1 {
		return errChanged
	}

	return nil
}

func (s *Store) SaveRun(ctx context.Context, run domain.Run) error {
	var code pgtype.Text
	var retryable pgtype.Bool
	if run.Failure != nil {
		code = text(run.Failure.Code)
		retryable = pgtype.Bool{Bool: run.Failure.Retryable, Valid: true}
	}

	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_analysis_runs SET
  status=$2,progress_stage=$3,failure_code=$4,failure_retryable=$5,updated_at=$6,completed_at=$7,version=$8
WHERE id=$1 AND version=$8-1`,
		run.ID, run.Status, run.ProgressStage, code, retryable, run.UpdatedAt, run.CompletedAt, run.Version)
	if err != nil {
		return err
	}
	if count != 1 {
		return errChanged
	}

	return nil
}

// moment reads an absent time as the zero time.
func moment(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}

	return value.UTC()
}

// text and instant store an absent value as NULL.
func text(value string) pgtype.Text { return pgtype.Text{String: value, Valid: value != ""} }

func instant(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value, Valid: !value.IsZero()}
}
