package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

func (s *Store) ArtifactByID(ctx context.Context, session ident.SessionID, id int64) (*importsession.ArtifactView, error) {
	return s.readArtifactSlot(ctx, session, &id, nil)
}

func (s *Store) ArtifactByRole(ctx context.Context, session ident.SessionID, role string) (*importsession.ArtifactView, error) {
	return s.readArtifactSlot(ctx, session, nil, &role)
}

func (s *Store) readArtifactSlot(ctx context.Context, session ident.SessionID, id *int64, role *string) (*importsession.ArtifactView, error) {
	var view importsession.ArtifactView
	err := s.scope.Scan(ctx, s.pool, `
SELECT id::text, import_session_id::text, artifact_role, filename, content_type, byte_size, content_sha256,
       dialect_candidate, retention_status, raw_expires_at, uploaded_at, deleted_at,
       retention_status='ACTIVE' AND raw_expires_at>statement_timestamp()
           AND nullif(btrim(object_key),'') IS NOT NULL AND COALESCE(octet_length(wrapped_dek),0)>0
           AND nullif(btrim(key_version),'') IS NOT NULL
FROM trading_source_artifacts
WHERE import_session_id=$1 AND COALESCE(id=$2,artifact_role=$3)
FOR UPDATE`, []any{int64(session), id, role},
		&view.ID, &view.ImportSessionID, &view.Role, &view.Filename, &view.ContentType, &view.ByteSize, &view.SHA256,
		&view.DialectCandidate, &view.RetentionStatus, &view.RawExpiresAt, &view.UploadedAt, &view.DeletedAt, &view.RawReparseAvailable)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, safe(err)
	}

	content := rawartifact.Content{Role: view.Role, ContentType: view.ContentType, ByteSize: view.ByteSize,
		SHA256: view.SHA256, DialectCandidate: view.DialectCandidate}
	if !content.Valid() || view.UploadedAt.IsZero() || !view.RawExpiresAt.After(view.UploadedAt) {
		return nil, importartifact.ErrIntegrity
	}
	view.UploadedAt, view.RawExpiresAt = view.UploadedAt.UTC(), view.RawExpiresAt.UTC()
	if view.DeletedAt != nil {
		at := view.DeletedAt.UTC()
		view.DeletedAt = &at
	}

	return &view, nil
}
