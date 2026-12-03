package importing

import (
	"context"
	"errors"
	"io"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

type CheckArtifactUpload func(context.Context, account.OwnerID, book.ID, importing.ID) (persistence.ArtifactSession, error)

type ArtifactUploader struct {
	check        CheckArtifactUpload
	nextID       func(context.Context) (int64, error)
	storage      storage.RawArtifactStorage
	register     importartifact.Register
	cleanupError func(error)
}

func NewArtifactUploader(check CheckArtifactUpload, nextID func(context.Context) (int64, error),
	store storage.RawArtifactStorage, register importartifact.Register, cleanupError func(error)) ArtifactUploader {
	return ArtifactUploader{check: check, nextID: nextID, storage: store, register: register, cleanupError: cleanupError}
}

func (u ArtifactUploader) Upload(ctx context.Context, cmd importartifact.UploadCommand, source io.Reader) (importartifact.Result, error) {
	owner, ownerErr := parseID(cmd.OwnerID)
	parent, parentErr := parseID(cmd.BookID)
	sessionID, sessionErr := parseID(cmd.SessionID)
	if ownerErr != nil || parentErr != nil || sessionErr != nil || source == nil {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}
	if !idempotency.ValidKey(cmd.Key) {
		return importartifact.Result{}, importartifact.ErrInvalidKey
	}
	if cmd.ByteSize > importing.MaxRawArtifactBytes {
		return importartifact.Result{}, importartifact.ErrTooLarge
	}

	content := importing.ArtifactContent{Role: cmd.Role, ContentType: cmd.ContentType, ByteSize: cmd.ByteSize,
		SHA256: cmd.SHA256, DialectCandidate: cmd.DialectCandidate}
	if !content.Valid() {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}

	target, err := u.check(ctx, account.OwnerID(owner), book.ID(parent), importing.ID(sessionID))
	if err != nil {
		return importartifact.Result{}, err
	}
	if target.Status != importing.Received {
		return importartifact.Result{}, importartifact.ErrStateConflict
	}
	id, err := u.nextID(ctx)
	if cause := ctx.Err(); cause != nil {
		return importartifact.Result{}, cause
	}
	if err != nil || id <= 0 {
		return importartifact.Result{}, importartifact.ErrUnavailable
	}

	object, err := u.storage.Prepare(ctx, storage.RawCandidate{SessionID: target.ID, ArtifactID: id, Content: content}, source)
	if err != nil {
		return importartifact.Result{}, err
	}
	result, err := u.register(ctx, importartifact.Command{Key: cmd.Key, Object: importartifact.VerifiedObject{
		OwnerID: cmd.OwnerID, BookID: cmd.BookID, SessionID: cmd.SessionID, ArtifactID: id, SessionGeneration: target.Generation,
		Role: cmd.Role, ContentType: cmd.ContentType, ByteSize: cmd.ByteSize, SHA256: cmd.SHA256,
		DialectCandidate: cmd.DialectCandidate, ObjectKey: object.Key, KeyVersion: object.KeyVersion, WrappedDEK: object.WrappedDEK,
	}})
	// An uncertain commit may have adopted this very Object. A successful replay may also
	// return the supplied candidate ID. In both cases leave the Object available.
	if !errors.Is(err, importartifact.ErrOutcomeUnknown) && result.Artifact.ID != strconv.FormatInt(id, 10) {
		if cleanupErr := u.storage.Discard(object); cleanupErr != nil {
			u.cleanupError(importartifact.ErrUploadCleanup)
		}
	}
	return result, err
}
