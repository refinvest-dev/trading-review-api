// Package normalization stores the Worker state of admitted Normalization Runs.
package normalization

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	_ persistence.ArtifactGrantReader   = (*Grants)(nil)
	_ persistence.ArtifactGrantConsumer = (*Grants)(nil)
	_ persistence.ArtifactGrantStore    = (*GrantStore)(nil)
)

// liveGrantScope is the one rule for who may still read an artifact: active parents, a validating Session
// whose active Run owns the dispatch, and an artifact that is still retained.
const liveGrantScope = `
  s.id=r.import_session_id AND s.active_normalization_run_id=r.id
  AND s.status='VALIDATING' AND NOT s.deletion_pending
  AND b.id=s.trading_book_id AND b.owner_member_id=s.owner_member_id AND b.status='ACTIVE'
  AND c.id=b.account_id AND c.owner_member_id=b.owner_member_id AND c.status='ACTIVE'
  AND d.run_id=r.id AND r.trading_book_id=b.id AND r.owner_member_id=s.owner_member_id
  AND r.status IN ('DISPATCH_PENDING','SUBMITTED','RUNNING','RETRY_WAIT')
  AND a.import_session_id=s.id AND a.retention_status='ACTIVE' AND a.deleted_at IS NULL
  AND a.object_key IS NOT NULL`

// Grants runs the single-statement reads and the single-use update on the pool.
type Grants struct{ pool *pgxpool.Pool }

func NewGrants(pool *pgxpool.Pool) *Grants { return &Grants{pool: pool} }

func (g *Grants) LoadGrantSource(ctx context.Context, binding persistence.ArtifactGrantBinding) (persistence.ArtifactGrantSource, bool, error) {
	var source persistence.ArtifactGrantSource
	err := g.pool.QueryRow(ctx, `
SELECT a.object_key,a.artifact_role,a.content_sha256,a.byte_size,a.content_type,a.raw_expires_at
FROM trading_normalization_dispatches d,trading_normalization_runs r,trading_import_sessions s,
     trading_books b,trading_accounts c,trading_source_artifacts a
WHERE d.id=$1::uuid AND s.id=$2 AND a.id=$3 AND r.attempt_token=$4::uuid
  AND s.deletion_generation=$5 AND r.deletion_generation=$5 AND`+liveGrantScope,
		binding.DispatchID, binding.SessionID, binding.ArtifactID, binding.AttemptToken, binding.DeletionGeneration,
	).Scan(&source.ObjectKey, &source.Role, &source.SHA256, &source.ByteSize, &source.ContentType, &source.RawExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ArtifactGrantSource{}, false, nil
	}
	if err != nil {
		return persistence.ArtifactGrantSource{}, false, err
	}
	return source, true, nil
}

// ConsumeGrant is one autocommit UPDATE: two concurrent redemptions cannot both change consumed_at.
func (g *Grants) ConsumeGrant(ctx context.Context, tokenHash string, now time.Time) (persistence.ConsumedArtifactGrant, bool, error) {
	var grant persistence.ConsumedArtifactGrant
	err := g.pool.QueryRow(ctx, `
UPDATE trading_artifact_read_grants g SET consumed_at=$2
FROM trading_normalization_dispatches d,trading_normalization_runs r,trading_import_sessions s,
     trading_books b,trading_accounts c,trading_source_artifacts a
WHERE g.token_hash=$1 AND g.consumed_at IS NULL AND g.expires_at>$2 AND a.raw_expires_at>$2
  AND d.id=g.logical_job_id AND s.id=g.session_id AND a.id=g.artifact_id
  AND r.attempt_token=g.attempt_token AND r.deletion_generation=g.deletion_generation
  AND s.deletion_generation=g.deletion_generation
  AND a.artifact_role=g.artifact_role AND a.content_sha256=g.raw_sha256 AND`+liveGrantScope+`
RETURNING a.id,a.object_key,a.key_version,a.wrapped_dek,a.content_sha256,a.byte_size,a.content_type`,
		tokenHash, now,
	).Scan(&grant.ArtifactID, &grant.ObjectKey, &grant.KeyVersion, &grant.WrappedDEK, &grant.SHA256, &grant.ByteSize, &grant.ContentType)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ConsumedArtifactGrant{}, false, nil
	}
	if err != nil {
		return persistence.ConsumedArtifactGrant{}, false, err
	}
	return grant, true, nil
}

// GrantStore is bound to one transaction of the Runner.
type GrantStore struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func NewGrantStore(pool *pgxpool.Pool, scope *database.Scope) *GrantStore {
	return &GrantStore{pool: pool, scope: scope}
}

// LockGrantParents waits behind a deletion admission, so InsertGrant observes its commit.
func (s *GrantStore) LockGrantParents(ctx context.Context, binding persistence.ArtifactGrantBinding) (bool, error) {
	var accountID, bookID, locked int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT b.account_id,b.id FROM trading_import_sessions s
JOIN trading_books b ON b.id=s.trading_book_id AND b.owner_member_id=s.owner_member_id
WHERE s.id=$1`, []any{binding.SessionID}, &accountID, &bookID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	for _, lock := range []struct {
		query string
		args  []any
	}{
		{`SELECT id FROM trading_accounts WHERE id=$1 FOR SHARE`, []any{accountID}},
		{`SELECT id FROM trading_books WHERE id=$1 FOR SHARE`, []any{bookID}},
		{`SELECT id FROM trading_import_sessions WHERE id=$1 AND trading_book_id=$2 FOR SHARE`, []any{binding.SessionID, bookID}},
	} {
		err := s.scope.Scan(ctx, s.pool, lock.query, lock.args, &locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *GrantStore) InsertGrant(ctx context.Context, record persistence.ArtifactGrantRecord) (bool, error) {
	binding, source := record.Binding, record.Source
	rows, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_artifact_read_grants
 (token_hash,artifact_id,logical_job_id,session_id,artifact_role,raw_sha256,attempt_token,deletion_generation,
  expires_at,created_at)
SELECT $6,a.id,d.id,s.id,a.artifact_role,a.content_sha256,r.attempt_token,s.deletion_generation,$7,$8
FROM trading_normalization_dispatches d,trading_normalization_runs r,trading_import_sessions s,
     trading_books b,trading_accounts c,trading_source_artifacts a
WHERE d.id=$1::uuid AND s.id=$2 AND a.id=$3 AND r.attempt_token=$4::uuid
  AND s.deletion_generation=$5 AND r.deletion_generation=$5
  AND a.object_key=$9 AND a.artifact_role=$10 AND a.content_sha256=$11 AND a.byte_size=$12 AND a.content_type=$13
  AND a.raw_expires_at>$8 AND`+liveGrantScope,
		binding.DispatchID, binding.SessionID, binding.ArtifactID, binding.AttemptToken, binding.DeletionGeneration,
		record.TokenHash, record.ExpiresAt, record.CreatedAt,
		source.ObjectKey, source.Role, source.SHA256, source.ByteSize, source.ContentType)
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}
