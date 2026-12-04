package importing

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var _ persistence.ImportArtifactStore = (*Store)(nil)

func (s *Store) ArtifactBook(ctx context.Context, owner account.OwnerID, session importing.ID) (book.ID, error) {
	var parent book.ID
	err := s.scope.Scan(ctx, s.pool, `SELECT trading_book_id FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2`,
		[]any{int64(session), int64(owner)}, &parent)
	switch {
	case err == nil && parent > 0:
		return parent, nil
	case err == nil:
		return 0, importartifact.ErrIntegrity
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, safe(err)
	}

	if err := s.deleted(ctx, owner, int64(session), "TRADING_IMPORT_SESSION"); err != nil {
		return 0, err
	}
	return 0, importartifact.ErrNotFound
}

func (s *Store) LockArtifactSession(ctx context.Context, owner account.OwnerID, parent book.ID, id importing.ID) (persistence.ArtifactSession, error) {
	if _, err := s.LoadParentByBookID(ctx, owner, parent); err != nil {
		return persistence.ArtifactSession{}, err
	}

	target := persistence.ArtifactSession{Owner: owner, BookID: parent, ID: id}
	var deletionPending bool
	rowErr := s.scope.Scan(ctx, s.pool, `
SELECT status, deletion_generation, deletion_pending, version
FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2 AND trading_book_id=$3 FOR UPDATE`,
		[]any{int64(id), int64(owner), int64(parent)}, &target.Status, &target.Generation, &deletionPending, &target.Version)
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return persistence.ArtifactSession{}, safe(rowErr)
	}
	if err := s.deleted(ctx, owner, int64(id), "TRADING_IMPORT_SESSION"); err != nil {
		return persistence.ArtifactSession{}, err
	}
	if errors.Is(rowErr, pgx.ErrNoRows) {
		return persistence.ArtifactSession{}, importartifact.ErrNotFound
	}
	if deletionPending {
		return persistence.ArtifactSession{}, importartifact.ErrDeleted
	}
	if target.Generation < 0 || target.Version < 0 || target.Version == math.MaxInt64 {
		return persistence.ArtifactSession{}, importartifact.ErrIntegrity
	}

	return target, nil
}

func (s *Store) ClaimArtifactKey(ctx context.Context, owner account.OwnerID, key, fp string) (persistence.ArtifactClaim, error) {
	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_idempotency(owner_member_id,operation_id,request_key,payload_fingerprint)
VALUES($1,'uploadTradingImportArtifact',$2,$3)
ON CONFLICT(owner_member_id,operation_id,request_key) DO NOTHING`, int64(owner), key, fp)
	if err != nil {
		return persistence.ArtifactClaim{}, safe(err)
	}
	if count == 1 {
		return persistence.ArtifactClaim{New: true}, nil
	}

	// A separate READ COMMITTED statement observes the winner after a unique-index wait.
	var claim persistence.ArtifactClaim
	var id *int64
	err = s.scope.Scan(ctx, s.pool, `
SELECT resource_id, payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id='uploadTradingImportArtifact' AND request_key=$2 FOR UPDATE`,
		[]any{int64(owner), key}, &id, &claim.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ArtifactClaim{}, importartifact.ErrIntegrity
	}
	if err != nil {
		return persistence.ArtifactClaim{}, safe(err)
	}
	if id == nil {
		return persistence.ArtifactClaim{}, importartifact.ErrIntegrity
	}
	claim.ArtifactID = *id

	return claim, nil
}

func (s *Store) CompleteArtifactKey(ctx context.Context, owner account.OwnerID, key string, id int64) error {
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_idempotency SET resource_id=$3
WHERE owner_member_id=$1 AND operation_id='uploadTradingImportArtifact' AND request_key=$2 AND resource_id IS NULL`,
		int64(owner), key, id)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importartifact.ErrIntegrity
	}

	return nil
}

func (s *Store) InsertArtifact(ctx context.Context, target persistence.ArtifactSession, artifact persistence.NewImportArtifact) error {
	content := artifact.Content
	object := artifact.Object
	count, err := s.scope.Exec(ctx, s.pool, `
WITH touched AS (
    UPDATE trading_import_sessions SET updated_at=statement_timestamp(), version=version+1
    WHERE id=$1 AND owner_member_id=$2 AND trading_book_id=$3 AND deletion_generation=$4 AND version=$5
      AND status='RECEIVED' AND NOT deletion_pending AND updated_at<=statement_timestamp()
    RETURNING id, updated_at
)
INSERT INTO trading_source_artifacts(
    id, import_session_id, artifact_role, content_type, byte_size, content_sha256, dialect_candidate,
    object_key, wrapped_dek, key_version, upload_status, retention_status, uploaded_at, raw_expires_at)
SELECT $6, id, $7, $8, $9, $10, $11, $12, $13, $14, 'UPLOADED', 'ACTIVE', updated_at, updated_at+interval '24 hours'
FROM touched`,
		int64(target.ID), int64(target.Owner), int64(target.BookID), target.Generation, target.Version, artifact.ID,
		content.Role, content.ContentType, content.ByteSize, content.SHA256, content.DialectCandidate,
		object.Key, object.WrappedDEK, object.KeyVersion)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importartifact.ErrStateConflict
	}

	return nil
}
