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
	_ persistence.DispatchQueue  = (*Dispatches)(nil)
	_ persistence.DispatchPermit = (*Dispatches)(nil)
	_ persistence.DispatchStore  = (*DispatchStore)(nil)
)

const unlockTimeout = 5 * time.Second

var (
	errUnlock       = errors.New("transition fence release failed")
	errStateChanged = errors.New("normalization state changed under lock")
)

// Dispatches claims dispatches and holds the transition fence on the pool.
type Dispatches struct {
	pool    *pgxpool.Pool
	sending chan struct{}
}

func NewDispatches(pool *pgxpool.Pool) *Dispatches {
	return &Dispatches{pool: pool, sending: make(chan struct{}, 1)}
}

// WithDispatchPermit keeps one dedicated connection with the shared session lock while fn runs, so a PAUSE that
// takes the exclusive lock commits only after this send and its record have ended.
//
// fn needs a second connection, so only one permit per instance is out at a time: several holders could take the
// whole pool and wait for each other. A busy instance reports open=false without running fn.
func (d *Dispatches) WithDispatchPermit(ctx context.Context, fn func(context.Context) error) (open bool, err error) {
	select {
	case d.sending <- struct{}{}:
		defer func() { <-d.sending }()
	default:
		return false, nil
	}
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock_shared(hashtext(current_schema()), 28028)`); err != nil {
		// The lock state of this connection is unknown, so it must not return to the pool.
		_ = conn.Conn().Close(context.WithoutCancel(ctx))
		return false, err
	}
	defer func() {
		unlock, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
		defer cancel()
		var released bool
		scanErr := conn.QueryRow(unlock,
			`SELECT pg_advisory_unlock_shared(hashtext(current_schema()), 28028)`).Scan(&released)
		if scanErr != nil || !released {
			_ = conn.Conn().Close(unlock)
			err = errors.Join(err, errUnlock)
		}
	}()

	var paused bool
	if err := conn.QueryRow(ctx, `SELECT paused FROM trading_normalization_transition WHERE singleton`).Scan(&paused); err != nil {
		return false, err
	}
	if paused {
		return false, nil
	}
	return true, fn(ctx)
}

const claimReturning = `
FROM due, trading_normalization_runs r
WHERE d.id=due.id AND r.id=d.run_id
RETURNING d.id::text,d.compute_key,d.attempt_count,d.result_schema_version,d.result_hash_specification_version,
  r.result_schema_version,r.result_hash_specification_version,r.id::text,r.attempt_token::text,
  r.owner_member_id,r.trading_book_id,r.import_session_id,r.deletion_generation,r.input_fingerprint,
  r.input_json::text,COALESCE(r.input_identity_json::text,''),r.instrument_terms_json::text,
  COALESCE(r.result_delivery_policy_json::text,''),r.retry_policy_version,r.retry_policy_json::text,r.created_at`

func (d *Dispatches) ClaimUnsent(ctx context.Context, owner string, now, until time.Time) (persistence.ClaimedDispatch, bool, error) {
	return d.claim(ctx, `create_started_at IS NULL`, owner, now, until)
}

func (d *Dispatches) ClaimUnresolved(ctx context.Context, owner string, now, until time.Time) (persistence.ClaimedDispatch, bool, error) {
	return d.claim(ctx, `create_started_at IS NOT NULL AND COALESCE(last_failure_code,'') NOT IN ('`+
		persistence.CreateOutcomeHeld+`','`+persistence.SourceArtifactHeld+`')`, owner, now, until)
}

// supportedPins are the result pairs this Worker takes from submission to publication. A dispatch or a result of
// another pair is left for a Worker that supports it.
var supportedPins = []domain.ResultPin{domain.ResultPinV1, domain.ResultPinV2}

// supportedPinColumns are the supported pairs as the two parallel arrays a claim matches against.
func supportedPinColumns() (schemas, hashSpecifications []string) {
	for _, pin := range supportedPins {
		schemas = append(schemas, pin.SchemaVersion)
		hashSpecifications = append(hashSpecifications, pin.HashSpecificationVersion)
	}
	return schemas, hashSpecifications
}

// claim commits the lease and the send intent before anything external happens. A dispatch of another result pair
// is left untouched for a Worker that can submit it.
func (d *Dispatches) claim(ctx context.Context, condition, owner string, now, until time.Time) (persistence.ClaimedDispatch, bool, error) {
	schemas, hashSpecifications := supportedPinColumns()
	var c persistence.ClaimedDispatch
	err := d.pool.QueryRow(ctx, `
WITH due AS (
  SELECT id FROM trading_normalization_dispatches
  WHERE status='PENDING' AND `+condition+` AND next_attempt_at<=$1
    AND (result_schema_version,result_hash_specification_version) IN (SELECT * FROM unnest($4::text[],$5::text[]))
    AND (lease_expires_at IS NULL OR lease_expires_at<=$1)
  ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE trading_normalization_dispatches d
SET lease_owner=$2::uuid,lease_expires_at=$3,attempt_count=d.attempt_count+1,updated_at=$1,
    create_started_at=COALESCE(d.create_started_at,clock_timestamp())`+claimReturning,
		now, owner, until, schemas, hashSpecifications,
	).Scan(&c.DispatchID, &c.ComputeKey, &c.AttemptCount, &c.DispatchPin.SchemaVersion, &c.DispatchPin.HashSpecificationVersion,
		&c.RunPin.SchemaVersion, &c.RunPin.HashSpecificationVersion, &c.RunID, &c.AttemptToken,
		&c.OwnerID, &c.BookID, &c.SessionID, &c.Generation, &c.InputFingerprint,
		&c.InputJSON, &c.IdentityJSON, &c.InstrumentTermsJSON,
		&c.DeliveryPolicyJSON, &c.RetryPolicyVersion, &c.RetryPolicyJSON, &c.RunCreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ClaimedDispatch{}, false, nil
	}
	if err != nil {
		return persistence.ClaimedDispatch{}, false, err
	}
	c.LeaseOwner = owner
	return c, true, nil
}

// stage names the dispatch status a claim holds and the Run statuses that go with it.
type stage struct{ dispatch, runs string }

var (
	submitting = stage{dispatch: "PENDING", runs: `'DISPATCH_PENDING','RETRY_WAIT'`}
	polling    = stage{dispatch: "SUBMITTED", runs: `'SUBMITTED','RUNNING'`}
)

// DispatchStore is bound to one transaction of the Runner and to the stage of its claim.
type DispatchStore struct {
	pool  *pgxpool.Pool
	scope *database.Scope
	stage stage
}

func NewDispatchStore(pool *pgxpool.Pool, scope *database.Scope) *DispatchStore {
	return &DispatchStore{pool: pool, scope: scope, stage: submitting}
}

func (s *DispatchStore) LockDispatchScope(ctx context.Context, c persistence.ClaimedDispatch) (bool, error) {
	return s.lockScope(ctx, c, "FOR SHARE")
}

// lockScope locks Account, Book and Session in that order and checks that the claim is still current.
func (s *DispatchStore) lockScope(ctx context.Context, c persistence.ClaimedDispatch, bookLock string) (bool, error) {
	var accountID int64
	err := s.scope.Scan(ctx, s.pool, `SELECT account_id FROM trading_books WHERE id=$1 AND owner_member_id=$2`,
		[]any{c.BookID, c.OwnerID}, &accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var accountStatus, bookStatus string
	for _, lock := range []struct {
		query  string
		id     int64
		status *string
	}{
		{`SELECT status FROM trading_accounts WHERE id=$1 AND owner_member_id=$2 FOR SHARE`, accountID, &accountStatus},
		{`SELECT status FROM trading_books WHERE id=$1 AND owner_member_id=$2 ` + bookLock, c.BookID, &bookStatus},
	} {
		err := s.scope.Scan(ctx, s.pool, lock.query, []any{lock.id, c.OwnerID}, lock.status)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}

	var current bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT status='VALIDATING' AND NOT deletion_pending AND deletion_generation=$4
       AND COALESCE(active_normalization_run_id=$5::uuid,false)
FROM trading_import_sessions WHERE id=$1 AND trading_book_id=$2 AND owner_member_id=$3 FOR UPDATE`,
		[]any{c.SessionID, c.BookID, c.OwnerID, c.Generation, c.RunID}, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !current || accountStatus != "ACTIVE" || bookStatus != "ACTIVE" {
		return false, nil
	}

	// The Session lock is held, so this later statement sees every committed change of its Run.
	err = s.scope.Scan(ctx, s.pool, `
SELECT attempt_token=$2::uuid AND deletion_generation=$3 AND status IN (`+s.stage.runs+`)
FROM trading_normalization_runs WHERE id=$1::uuid`,
		[]any{c.RunID, c.AttemptToken, c.Generation}, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return current, err
}

func (s *DispatchStore) RawAvailable(ctx context.Context, c persistence.ClaimedDispatch,
	artifacts []domain.ArtifactInput, now time.Time,
) (bool, error) {
	for _, a := range artifacts {
		var available bool
		if err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_source_artifacts WHERE id=$1 AND import_session_id=$2 AND content_sha256=$3
  AND byte_size=$4 AND retention_status='ACTIVE' AND deleted_at IS NULL AND object_key IS NOT NULL AND raw_expires_at>$5)`,
			[]any{a.ID, c.SessionID, a.SHA256, a.ContentLength, now}, &available); err != nil {
			return false, err
		}
		if !available {
			return false, nil
		}
	}
	return true, nil
}

// changeDispatch applies set only while this claim still owns the dispatch in its stage. set may use $4 and later.
func (s *DispatchStore) changeDispatch(ctx context.Context, c persistence.ClaimedDispatch, now time.Time,
	set string, args ...any,
) (bool, error) {
	rows, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_dispatches
SET lease_owner=NULL,lease_expires_at=NULL,updated_at=$3,`+set+`
WHERE id=$1::uuid AND lease_owner=$2::uuid AND lease_expires_at>$3 AND status='`+s.stage.dispatch+`'`,
		append([]any{c.DispatchID, c.LeaseOwner, now}, args...)...)
	return rows == 1, err
}

func (s *DispatchStore) audit(ctx context.Context, run, event string, code any, now time.Time) error {
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_audit(run_id,event,safe_failure_code,occurred_at) VALUES ($1::uuid,$2,$3,$4)`,
		run, event, code, now)
	return err
}

func (s *DispatchStore) MarkSubmitted(ctx context.Context, c persistence.ClaimedDispatch, jobID string, now time.Time) (bool, error) {
	changed, err := s.changeDispatch(ctx, c, now, `status='SUBMITTED',last_failure_code=NULL`)
	if err != nil || !changed {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_normalization_runs SET status='SUBMITTED',compute_job_id=$2,
started_at=COALESCE(started_at,$3),updated_at=$3,version=version+1 WHERE id=$1::uuid`, c.RunID, jobID, now); err != nil {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_normalization_attempts SET compute_job_id=$3
WHERE run_id=$1::uuid AND attempt_token=$2::uuid`, c.RunID, c.AttemptToken, jobID); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "COMPUTE_SUBMITTED", nil, now)
}

func (s *DispatchStore) ScheduleRetry(ctx context.Context, c persistence.ClaimedDispatch, code string, next, now time.Time) (bool, error) {
	changed, err := s.changeDispatch(ctx, c, now, `create_started_at=NULL,next_attempt_at=$4,last_failure_code=$5`, next, code)
	if err != nil || !changed {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_normalization_runs SET status='RETRY_WAIT',last_failure_code=$2,
next_attempt_at=$3,updated_at=$4,version=version+1 WHERE id=$1::uuid`, c.RunID, code, next, now); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "DISPATCH_RETRY", code, now)
}

func (s *DispatchStore) Hold(ctx context.Context, c persistence.ClaimedDispatch, code string, next, now time.Time) (bool, error) {
	changed, err := s.changeDispatch(ctx, c, now, `next_attempt_at=$4,last_failure_code=$5`, next, code)
	if err != nil || !changed {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, code, code, now)
}

func (s *DispatchStore) MarkObsolete(ctx context.Context, c persistence.ClaimedDispatch, now time.Time) (bool, error) {
	return s.finish(ctx, c, "OBSOLETE", nil, now)
}

func (s *DispatchStore) MarkFailed(ctx context.Context, c persistence.ClaimedDispatch,
	failure persistence.DispatchFailure, now time.Time,
) (bool, error) {
	changed, err := s.finish(ctx, c, "TERMINAL_FAILURE", failure.Code, now)
	if err != nil || !changed {
		return false, err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_import_sessions SET status='PROCESSING_FAILED',failure_code=$3,
failure_retryable=$4,failure_user_action=$5,failure_occurred_at=$6,updated_at=GREATEST(updated_at,$6),version=version+1
WHERE id=$1 AND active_normalization_run_id=$2::uuid AND status='VALIDATING' AND NOT deletion_pending`,
		c.SessionID, c.RunID, failure.Code, failure.Retryable, failure.UserAction, now); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "PROCESSING_FAILED", failure.Code, now)
}

// finish ends the dispatch and, unless another writer already ended the Run, its Run and open attempt.
func (s *DispatchStore) finish(ctx context.Context, c persistence.ClaimedDispatch, state string, code any, now time.Time) (bool, error) {
	changed, err := s.changeDispatch(ctx, c, now, `status=$4,last_failure_code=$5`, state, code)
	if err != nil || !changed {
		return false, err
	}
	rows, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_runs SET status=$2,last_failure_code=$3,
completed_at=$4,updated_at=$4,version=version+1
WHERE id=$1::uuid AND status IN (`+s.stage.runs+`)`, c.RunID, state, code, now)
	if err != nil {
		return false, err
	}
	if rows == 0 {
		return true, nil
	}
	_, err = s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_attempts SET completed_at=$2,result_category=$3,
safe_failure_code=$4 WHERE run_id=$1::uuid AND completed_at IS NULL`, c.RunID, now, state, code)
	return err == nil, err
}

// exactlyOne rolls the transaction back when a row the locks should have protected is gone.
func (s *DispatchStore) exactlyOne(ctx context.Context, query string, args ...any) error {
	rows, err := s.scope.Exec(ctx, s.pool, query, args...)
	if err == nil && rows != 1 {
		err = errStateChanged
	}
	return err
}
