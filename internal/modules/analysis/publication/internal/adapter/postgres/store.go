// Package postgres claims completed Analysis Dispatches, stores and publishes their results and keeps the outbox of
// their acknowledgements.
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
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	_ port.Store = (*Store)(nil)
	_ port.Queue = (*Queue)(nil)

	errChanged = errors.New("analysis dispatch, run or stage changed under its lock")
)

// What a claim takes: a result to receive has no stage, or one that an earlier receipt did not finish. A sealed one
// needs no Compute any more.
const (
	unreceived = `NOT EXISTS (SELECT 1 FROM trading_analysis_results r WHERE r.run_id=d.run_id AND r.status<>'STAGING')`
	sealed     = `EXISTS (SELECT 1 FROM trading_analysis_results r WHERE r.run_id=d.run_id AND r.status='SEALED')`
)

func claimQuery(which string) string {
	return `
WITH due AS (
  SELECT d.run_id FROM trading_analysis_dispatches d
  WHERE d.status='RESULT_READY' AND d.next_attempt_at<=clock_timestamp()
    AND (d.lease_until IS NULL OR d.lease_until<=clock_timestamp())
    AND ` + which + `
  ORDER BY d.next_attempt_at,d.run_id
  FOR UPDATE OF d SKIP LOCKED LIMIT 1
)
UPDATE trading_analysis_dispatches d
SET claim_epoch=d.claim_epoch+1,lease_nonce=$1::uuid,
  lease_until=clock_timestamp()+make_interval(secs=>$2),version=d.version+1,updated_at=clock_timestamp()
FROM due WHERE d.run_id=due.run_id
RETURNING d.run_id,d.claim_epoch,d.version`
}

// Queue claims outside any caller transaction: one statement takes the lease.
type Queue struct{ pool *pgxpool.Pool }

func NewQueue(pool *pgxpool.Pool) *Queue { return &Queue{pool: pool} }

func (q *Queue) Claim(ctx context.Context, nonce string, lease time.Duration) (port.Claim, bool, error) {
	return q.claim(ctx, unreceived, nonce, lease)
}

func (q *Queue) ClaimSealed(ctx context.Context, nonce string, lease time.Duration) (port.Claim, bool, error) {
	return q.claim(ctx, sealed, nonce, lease)
}

func (q *Queue) claim(ctx context.Context, which, nonce string, lease time.Duration) (port.Claim, bool, error) {
	claim := port.Claim{Nonce: nonce}
	err := q.pool.QueryRow(ctx, claimQuery(which), nonce, lease.Seconds()).Scan(&claim.RunID, &claim.Epoch, &claim.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Claim{}, false, nil
	}
	if err != nil {
		return port.Claim{}, false, err
	}

	return claim, true, nil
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
	var nonce, jobID, token, payload, resultHash, failure pgtype.Text
	var until, expires *time.Time
	var maxPayload pgtype.Int8
	err := s.scope.Scan(ctx, s.pool, `
SELECT status,claim_epoch,lease_nonce::text,lease_until,version,next_attempt_at,
  job_id,max_payload_bytes,compute_attempt_token,terminal_payload_id,terminal_result_hash,
  result_failures,last_failure_code,result_transfer_mismatched,result_expires_at
FROM trading_analysis_dispatches WHERE run_id=$1 FOR UPDATE`, []any{runID},
		&d.Phase, &d.ClaimEpoch, &nonce, &until, &d.Version, &d.NextAttemptAt,
		&jobID, &maxPayload, &token, &payload, &resultHash,
		&d.Failures, &failure, &d.TransferMismatched, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Dispatch{}, false, nil
	}
	if err != nil {
		return port.Dispatch{}, false, err
	}

	d.LeaseNonce, d.JobID, d.MaxPayloadBytes = nonce.String, jobID.String, maxPayload.Int64
	d.AttemptToken, d.PayloadID, d.ResultHash = token.String, payload.String, resultHash.String
	d.LastFailureCode = failure.String
	d.LeaseUntil, d.ExpiresAt = moment(until), moment(expires)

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
	return s.one(ctx, `
UPDATE trading_analysis_dispatches SET
  status=$2,lease_nonce=$3::uuid,lease_until=$4,version=$5,next_attempt_at=$6,updated_at=$7,
  result_failures=$8,last_failure_code=$9,result_transfer_mismatched=$10,result_expires_at=$11
WHERE run_id=$1 AND version=$5-1`,
		d.RunID, d.Phase, text(d.LeaseNonce), instant(d.LeaseUntil), d.Version, d.NextAttemptAt, at,
		d.Failures, text(d.LastFailureCode), d.TransferMismatched, instant(d.ExpiresAt))
}

func (s *Store) SaveRun(ctx context.Context, run domain.Run) error {
	var code pgtype.Text
	var retryable pgtype.Bool
	if run.Failure != nil {
		code = text(run.Failure.Code)
		retryable = pgtype.Bool{Bool: run.Failure.Retryable, Valid: true}
	}

	return s.one(ctx, `
UPDATE trading_analysis_runs SET
  status=$2,progress_stage=$3,failure_code=$4,failure_retryable=$5,updated_at=$6,completed_at=$7,version=$8
WHERE id=$1 AND version=$8-1`,
		run.ID, run.Status, run.ProgressStage, code, retryable, run.UpdatedAt, run.CompletedAt, run.Version)
}

// one runs a statement that has to change exactly one row.
func (s *Store) one(ctx context.Context, statement string, arguments ...any) error {
	count, err := s.scope.Exec(ctx, s.pool, statement, arguments...)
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
