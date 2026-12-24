// Package postgres claims Analysis Dispatches and stores what happens to them.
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
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// budgetVersion names the set of retry budgets a claimed Dispatch is read with (D9-6).
const budgetVersion = "ANALYSIS_PREPARATION_V1"

var (
	_ port.Store = (*Store)(nil)
	_ port.Queue = (*Queue)(nil)

	errChanged = errors.New("analysis dispatch or run changed under its lock")
	errPhase   = errors.New("analysis dispatch phase is not claimed")
)

// claims holds one query per claimed phase. Each names its own phase and fence, so that no predicate mixes a
// Run that may have been sent with one that cannot (D9-1). The planner picks the due index for each.
var claims = map[string]string{
	port.PhasePrepare: claimQuery(`status='PENDING' AND create_started_at IS NULL`),
	port.PhaseReady:   claimQuery(`status='SUBMIT_READY' AND create_started_at IS NULL`),
	port.PhaseUnknown: claimQuery(`status='CREATE_UNKNOWN' AND create_started_at IS NOT NULL`),
}

func claimQuery(phase string) string {
	return `
WITH due AS (
  SELECT run_id FROM trading_analysis_dispatches
  WHERE ` + phase + ` AND next_attempt_at<=clock_timestamp()
    AND (lease_until IS NULL OR lease_until<=clock_timestamp())
  ORDER BY next_attempt_at,run_id
  FOR UPDATE SKIP LOCKED LIMIT 1
)
UPDATE trading_analysis_dispatches d
SET claim_epoch=d.claim_epoch+1,lease_nonce=$1::uuid,
  lease_until=clock_timestamp()+make_interval(secs=>$2),version=d.version+1,updated_at=clock_timestamp(),
  budget_version=COALESCE(d.budget_version,$3)
FROM due WHERE d.run_id=due.run_id
RETURNING d.run_id,d.claim_epoch,d.version`
}

// Queue claims outside any caller transaction: one statement takes the lease.
type Queue struct{ pool *pgxpool.Pool }

func NewQueue(pool *pgxpool.Pool) *Queue { return &Queue{pool: pool} }

// CountHeld reads the held Dispatches without locking them.
func (q *Queue) CountHeld(ctx context.Context) (int, error) {
	var held int
	err := q.pool.QueryRow(ctx, `SELECT count(*) FROM trading_analysis_dispatches WHERE status=$1`,
		port.PhaseHeld).Scan(&held)

	return held, err
}

func (q *Queue) Claim(ctx context.Context, phase, nonce string, lease time.Duration) (port.Claim, bool, error) {
	query, known := claims[phase]
	if !known {
		return port.Claim{}, false, errPhase
	}

	claim := port.Claim{Phase: phase, Nonce: nonce}
	err := q.pool.QueryRow(ctx, query, nonce, lease.Seconds(), budgetVersion).
		Scan(&claim.RunID, &claim.Epoch, &claim.Version)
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
	var nonce, failure, key, token, schema, hashSpecification, retryPolicy, jobID pgtype.Text
	var until, sent, jobCreated, cutoff, grantExpires *time.Time
	var maxPayload, grantRevision pgtype.Int8
	var attempt pgtype.Int4
	err := s.scope.Scan(ctx, s.pool, `
SELECT status,claim_epoch,lease_nonce::text,lease_until,version,next_attempt_at,
  prepare_failures,create_failures,unknown_resends,last_failure_code,
  compute_key,attempt_token,max_payload_bytes,result_schema_version,result_hash_specification_version,
  retry_policy_version,create_started_at,job_id,job_attempt,grant_revision,job_created_at,retry_cutoff_at,
  grant_expires_at
FROM trading_analysis_dispatches WHERE run_id=$1 FOR UPDATE`, []any{runID},
		&d.Phase, &d.ClaimEpoch, &nonce, &until, &d.Version, &d.NextAttemptAt,
		&d.PrepareFailures, &d.CreateFailures, &d.UnknownResends, &failure,
		&key, &token, &maxPayload, &schema, &hashSpecification,
		&retryPolicy, &sent, &jobID, &attempt, &grantRevision, &jobCreated, &cutoff, &grantExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Dispatch{}, false, nil
	}
	if err != nil {
		return port.Dispatch{}, false, err
	}

	d.LeaseNonce, d.LastFailureCode = nonce.String, failure.String
	if until != nil {
		d.LeaseUntil = until.UTC()
	}
	if key.Valid {
		d.Intent = &port.Intent{
			ComputeKey: key.String, AttemptToken: token.String, MaxPayloadBytes: maxPayload.Int64,
			ResultSchemaVersion: schema.String, ResultHashSpecification: hashSpecification.String,
			RetryPolicyVersion: retryPolicy.String,
		}
	}
	d.SentAt = sent
	if grantExpires != nil {
		d.GrantExpiresAt = grantExpires.UTC()
	}
	if jobID.Valid {
		d.Job = &port.Job{ID: jobID.String, Attempt: int(attempt.Int32), GrantRevision: grantRevision.Int64}
		if jobCreated != nil {
			d.Job.CreatedAt = jobCreated.UTC()
		}
		if cutoff != nil {
			d.Job.RetryCutoffAt = cutoff.UTC()
		}
	}

	return d, true, nil
}

func (s *Store) LoadBinding(ctx context.Context, runID int64) (port.Binding, bool, error) {
	var binding port.Binding
	var identity string
	err := s.scope.Scan(ctx, s.pool, `
SELECT input_identity_json,analysis_input_hash,capability_snapshot
FROM trading_analysis_input_bindings WHERE run_id=$1`, []any{runID},
		&identity, &binding.AnalysisInputHash, &binding.CapabilitySnapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Binding{}, false, nil
	}
	if err != nil {
		return port.Binding{}, false, err
	}
	binding.InputIdentityJSON = []byte(identity)

	return binding, true, nil
}

func (s *Store) SaveDispatch(ctx context.Context, d port.Dispatch, at time.Time) error {
	var intent port.Intent
	if d.Intent != nil {
		intent = *d.Intent
	}
	var job port.Job
	if d.Job != nil {
		job = *d.Job
	}

	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_analysis_dispatches SET
  status=$2,lease_nonce=$3::uuid,lease_until=$4,version=$5,next_attempt_at=$6,updated_at=$7,
  prepare_failures=$8,create_failures=$9,unknown_resends=$10,last_failure_code=$11,
  compute_key=$12,attempt_token=$13,max_payload_bytes=$14,result_schema_version=$15,
  result_hash_specification_version=$16,retry_policy_version=$17,create_started_at=$18,
  job_id=$19,job_attempt=$20,grant_revision=$21,job_created_at=$22,retry_cutoff_at=$23,grant_expires_at=$24
WHERE run_id=$1 AND version=$5-1`,
		d.RunID, d.Phase, text(d.LeaseNonce), instant(d.LeaseUntil), d.Version, d.NextAttemptAt, at,
		d.PrepareFailures, d.CreateFailures, d.UnknownResends, text(d.LastFailureCode),
		text(intent.ComputeKey), text(intent.AttemptToken), number(d.Intent != nil, intent.MaxPayloadBytes),
		text(intent.ResultSchemaVersion), text(intent.ResultHashSpecification), text(intent.RetryPolicyVersion),
		d.SentAt, text(job.ID), number(d.Job != nil, int64(job.Attempt)), number(d.Job != nil, job.GrantRevision),
		instant(job.CreatedAt), instant(job.RetryCutoffAt),
		instant(d.GrantExpiresAt))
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

// text, instant and number store an absent value as NULL.
func text(value string) pgtype.Text { return pgtype.Text{String: value, Valid: value != ""} }

func instant(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value, Valid: !value.IsZero()}
}

func number(present bool, value int64) pgtype.Int8 { return pgtype.Int8{Int64: value, Valid: present} }
