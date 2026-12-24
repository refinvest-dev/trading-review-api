package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
)

var _ port.GrantStore = (*Store)(nil)

func (s *Store) SentAttempt(ctx context.Context, runID int64) (string, bool, error) {
	var token string
	err := s.scope.Scan(ctx, s.pool, `
SELECT attempt_token FROM trading_analysis_dispatches
WHERE run_id=$1 AND create_started_at IS NOT NULL AND status IN ('CREATE_UNKNOWN','CREATE_HELD','SUBMITTED')`,
		[]any{runID}, &token)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}

	return token, err == nil, err
}

func (s *Store) InsertGrant(ctx context.Context, grant port.Grant) error {
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_input_grants(token_hash,run_id,ledger_revision_id,role,sha256,attempt_token,
  deletion_generation,expires_at,created_at)
VALUES($1,$2,$3::uuid,$4,$5,$6,$7,$8,$9)`,
		grant.TokenHash, grant.RunID, grant.RevisionID, grant.Role, grant.SHA256, grant.AttemptToken,
		grant.DeletionGeneration, grant.ExpiresAt, grant.CreatedAt)

	return err
}

func (s *Store) FindGrantRun(ctx context.Context, tokenHash string) (int64, bool, error) {
	var runID int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT run_id FROM trading_analysis_input_grants WHERE token_hash=$1 AND consumed_at IS NULL`,
		[]any{tokenHash}, &runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}

	return runID, err == nil, err
}

// ConsumeGrant changes consumed_at in one statement, so only one of concurrent redemptions can succeed.
func (s *Store) ConsumeGrant(ctx context.Context, tokenHash string, deletionGeneration int64, at time.Time) (
	port.File, bool, error,
) {
	var file port.File
	err := s.scope.Scan(ctx, s.pool, `
UPDATE trading_analysis_input_grants g SET consumed_at=$3
FROM trading_analysis_runs r, trading_analysis_input_bindings b, trading_analysis_input_files f,
  trading_analysis_dispatches d
WHERE g.token_hash=$1 AND g.consumed_at IS NULL AND g.expires_at>$3 AND g.deletion_generation=$2
  AND r.id=g.run_id AND r.status IN ('PENDING','RUNNING') AND r.ledger_revision_id=g.ledger_revision_id
  AND b.run_id=r.id AND b.ledger_revision_id=g.ledger_revision_id
  AND f.revision_id=g.ledger_revision_id AND f.role=g.role AND f.sha256=g.sha256
  AND d.run_id=r.id AND d.create_started_at IS NOT NULL AND d.attempt_token=g.attempt_token
  AND d.status IN ('CREATE_UNKNOWN','CREATE_HELD','SUBMITTED')
RETURNING f.revision_id::text,f.role,f.media_type,f.byte_size,f.sha256,f.key_version,f.wrapped_dek`,
		[]any{tokenHash, deletionGeneration, at},
		&file.RevisionID, &file.Role, &file.MediaType, &file.ByteSize, &file.SHA256, &file.KeyVersion,
		&file.WrappedDEK)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.File{}, false, nil
	}

	return file, err == nil, err
}
