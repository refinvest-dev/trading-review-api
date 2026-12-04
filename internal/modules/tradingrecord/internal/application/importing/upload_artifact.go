package importing

import (
	"context"
	"errors"
	"io"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

type CheckArtifactUpload func(context.Context, account.OwnerID, book.ID, importing.ID, int64) (persistence.ArtifactSession, error)

type ArtifactUploader struct {
	CandidateRecovery
	check        CheckArtifactUpload
	nextID       func(context.Context) (int64, error)
	storage      storage.RawArtifactStorage
	journal      persistence.RawUploadJournal
	register     func(context.Context, importartifact.Command, int64) (importartifact.Result, error)
	cleanupError func(error)
}

func NewArtifactUploader(check CheckArtifactUpload, nextID func(context.Context) (int64, error),
	store storage.RawArtifactStorage, journal persistence.RawUploadJournal,
	register func(context.Context, importartifact.Command, int64) (importartifact.Result, error),
	cleanupError func(error),
) ArtifactUploader {
	return ArtifactUploader{
		CandidateRecovery: NewCandidateRecovery(journal, store),
		check:             check, nextID: nextID, storage: store, journal: journal, register: register, cleanupError: cleanupError,
	}
}

func (u ArtifactUploader) Upload(ctx context.Context, cmd importartifact.UploadCommand, memberRevision int64, source io.Reader) (importartifact.Result, error) {
	owner, ownerErr := parseID(cmd.OwnerID)
	parent, parentErr := parseID(cmd.BookID)
	sessionID, sessionErr := parseID(cmd.SessionID)
	if ownerErr != nil || parentErr != nil || sessionErr != nil || source == nil {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}
	if memberRevision <= 0 {
		return importartifact.Result{}, importartifact.ErrAuthorityUnavailable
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

	target, err := u.check(ctx, account.OwnerID(owner), book.ID(parent), importing.ID(sessionID), memberRevision)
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

	key, err := u.storage.Reserve(ctx, target.ID, content.Role)
	if err != nil {
		return importartifact.Result{}, err
	}
	if err := u.journal.Reserve(ctx, persistence.RawUploadCandidate{ArtifactID: id, ObjectKey: key, Session: target}); err != nil {
		// Nothing has been written or sent to registration. An uncertain reservation
		// may leave a DB row for recovery, but this empty file can be unlinked.
		u.observeCleanup(u.storage.ReleaseReservation(key))
		return importartifact.Result{}, err
	}

	object, err := u.storage.Prepare(ctx, storage.RawCandidate{ObjectKey: key, SessionID: target.ID, ArtifactID: id, Content: content}, source)
	if err != nil {
		_, cleanupErr := u.discardCandidate(ctx, key, false)
		u.observeCleanup(cleanupErr)
		return importartifact.Result{}, err
	}
	registration := importartifact.Command{
		Key: cmd.Key,
		Object: importartifact.VerifiedObject{
			OwnerID: cmd.OwnerID, BookID: cmd.BookID, SessionID: cmd.SessionID, ArtifactID: id, SessionGeneration: target.Generation,
			Role: cmd.Role, ContentType: cmd.ContentType, ByteSize: cmd.ByteSize, SHA256: cmd.SHA256,
			DialectCandidate: cmd.DialectCandidate, ObjectKey: object.Key, KeyVersion: object.KeyVersion, WrappedDEK: object.WrappedDEK,
		},
	}
	result, err := u.register(ctx, registration, memberRevision)
	if !errors.Is(err, importartifact.ErrOutcomeUnknown) && (err != nil || !result.Created) {
		_, cleanupErr := u.discardCandidate(ctx, key, false)
		u.observeCleanup(cleanupErr)
	}
	return result, err
}

func (u ArtifactUploader) observeCleanup(err error) {
	if err != nil {
		u.cleanupError(importartifact.ErrUploadCleanup)
	}
}
