// Package postgres stores admitted Analysis Runs.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/port"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ port.Store = (*Store)(nil)

// Store uses the admission transaction. Database failures are returned as they are, so the transaction
// owner can classify them.
type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

// LockMember uses the Auth-owned function and shares the Member row lock with the admission. The
// function name is a candidate until Auth defines it.
func (s *Store) LockMember(ctx context.Context, ownerID, revision int64) error {
	var allowed pgtype.Bool
	err := s.scope.Scan(ctx, s.pool, `SELECT lock_trading_analysis_admit_member($1::bigint, $2::bigint)`,
		[]any{ownerID, revision}, &allowed)
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if err != nil || !allowed.Valid {
		return contract.ErrAuthorityUnavailable
	}
	if !allowed.Bool {
		return contract.ErrAuthorityDenied
	}

	return nil
}

func (s *Store) ClaimKey(ctx context.Context, ownerID int64, key string) (int64, error) {
	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_run_keys(owner_member_id,request_key) VALUES($1,$2)
ON CONFLICT(owner_member_id,request_key) DO NOTHING`, ownerID, key)
	if err != nil || count == 1 {
		return 0, err
	}

	// A separate READ COMMITTED statement observes the winner after a unique-index wait.
	var runID pgtype.Int8
	var retired bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT run_id,deletion_request_id IS NOT NULL FROM trading_analysis_run_keys
WHERE owner_member_id=$1 AND request_key=$2 FOR UPDATE`, []any{ownerID, key}, &runID, &retired)
	// The Run of a retired key belonged to a deleted Revision, so this request names another one.
	if err == nil && retired {
		return 0, contract.ErrPayloadConflict
	}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !runID.Valid {
		return 0, contract.ErrIntegrity
	}

	return runID.Int64, err
}

func (s *Store) BindKey(ctx context.Context, ownerID int64, key string, runID int64) error {
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_analysis_run_keys SET run_id=$3
WHERE owner_member_id=$1 AND request_key=$2 AND run_id IS NULL`, ownerID, key, runID)
	if err != nil {
		return err
	}
	if count != 1 {
		return contract.ErrIntegrity
	}

	return nil
}

const columns = `id,owner_member_id,trading_book_id,import_session_id,ledger_revision_id::text,
ledger_content_hash,reconciliation_manifest_hash,quality_status,
analytics_version_set_json,analytics_version_set_hash,analysis_config_json,analysis_config_hash,logical_key,
publish_as_latest,session_deletion_generation,book_deletion_generation,retry_of_run_id,preparation_deadline_at,
created_at,status,progress_stage,failure_code,failure_retryable,updated_at,completed_at,version`

func (s *Store) load(ctx context.Context, where string, args ...any) (domain.Run, error) {
	var run domain.Run
	var versionSet, config string
	var retryOf pgtype.Int8
	var failureCode pgtype.Text
	var retryable pgtype.Bool
	var completed *time.Time
	err := s.scope.Scan(ctx, s.pool, `SELECT `+columns+` FROM trading_analysis_runs WHERE `+where, args,
		&run.ID, &run.OwnerID, &run.BookID, &run.SessionID, &run.RevisionID,
		&run.LedgerContentHash, &run.ManifestHash, &run.QualityStatus,
		&versionSet, &run.VersionSetHash, &config, &run.ConfigHash, &run.LogicalKey,
		&run.PublishAsLatest, &run.SessionDeletionGeneration, &run.BookDeletionGeneration, &retryOf,
		&run.PreparationDeadline, &run.CreatedAt, &run.Status, &run.ProgressStage, &failureCode, &retryable,
		&run.UpdatedAt, &completed, &run.Version)
	if err != nil {
		return domain.Run{}, err
	}

	run.VersionSet, run.Config = []byte(versionSet), []byte(config)
	run.RetryOfRunID = retryOf.Int64
	run.PreparationDeadline = run.PreparationDeadline.UTC()
	run.CreatedAt, run.UpdatedAt = run.CreatedAt.UTC(), run.UpdatedAt.UTC()
	if completed != nil {
		at := completed.UTC()
		run.CompletedAt = &at
	}
	if failureCode.Valid {
		run.Failure = &domain.Failure{Code: failureCode.String, Retryable: retryable.Bool}
	}

	return run, nil
}

// LoadByID is used for the Run a key is bound to, so a missing row is a fault.
func (s *Store) LoadByID(ctx context.Context, ownerID, runID int64) (domain.Run, error) {
	run, err := s.load(ctx, `id=$1 AND owner_member_id=$2`, runID, ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Run{}, contract.ErrIntegrity
	}

	return run, err
}

func (s *Store) LoadLive(ctx context.Context, logicalKey string) (domain.Run, bool, error) {
	run, err := s.load(ctx, `logical_key=$1 AND status<>'FAILED'`, logicalKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Run{}, false, nil
	}

	return run, err == nil, err
}

func (s *Store) LatestFailedID(ctx context.Context, logicalKey string) (int64, error) {
	var id int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT id FROM trading_analysis_runs WHERE logical_key=$1 AND status='FAILED'
ORDER BY created_at DESC,id DESC LIMIT 1`, []any{logicalKey}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}

	return id, err
}

// Insert registers the identity first: its Record trigger rechecks the Book under the deletion lock
// order.
func (s *Store) Insert(ctx context.Context, run domain.Run) error {
	if _, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_run_identities(id,owner_member_id,trading_book_id) VALUES($1,$2,$3)`,
		run.ID, run.OwnerID, run.BookID); err != nil {
		return err
	}

	var retryOf *int64
	if run.RetryOfRunID != 0 {
		retryOf = &run.RetryOfRunID
	}
	if _, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_runs(id,owner_member_id,trading_book_id,import_session_id,ledger_revision_id,
  ledger_content_hash,reconciliation_manifest_hash,quality_status,
  analytics_version_set_json,analytics_version_set_hash,analysis_config_json,analysis_config_hash,logical_key,
  publish_as_latest,session_deletion_generation,book_deletion_generation,retry_of_run_id,preparation_deadline_at,
  created_at,status,progress_stage,updated_at,version)
VALUES($1,$2,$3,$4,$5::uuid,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		run.ID, run.OwnerID, run.BookID, run.SessionID, run.RevisionID,
		run.LedgerContentHash, run.ManifestHash, run.QualityStatus,
		string(run.VersionSet), run.VersionSetHash, string(run.Config), run.ConfigHash, run.LogicalKey,
		run.PublishAsLatest, run.SessionDeletionGeneration, run.BookDeletionGeneration, retryOf,
		run.PreparationDeadline, run.CreatedAt, run.Status, run.ProgressStage, run.UpdatedAt, run.Version); err != nil {
		return err
	}

	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_dispatches(run_id,status,next_attempt_at,created_at,updated_at)
VALUES($1,'PENDING',$2,$2,$2)`, run.ID, run.CreatedAt)

	return err
}
