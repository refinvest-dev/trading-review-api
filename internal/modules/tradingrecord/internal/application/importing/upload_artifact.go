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
	content, err := validateUpload(importartifact.UploadInput{
		Key: cmd.Key, Role: cmd.Role, ContentType: cmd.ContentType, ByteSize: cmd.ByteSize,
		SHA256: cmd.SHA256, DialectCandidate: cmd.DialectCandidate,
	})
	if err != nil {
		return importartifact.Result{}, err
	}

	target, err := u.checkTarget(ctx, account.OwnerID(owner), book.ID(parent), importing.ID(sessionID), memberRevision)
	if err != nil {
		return importartifact.Result{}, err
	}
	return u.storeUpload(ctx, target, cmd.Key, memberRevision, content, source)
}

// UploadSession resolves and checks the owner-scoped Session before the caller
// reads multipart. Its preflight generation is carried into final registration.
func (u ArtifactUploader) UploadSession(
	ctx context.Context, ownerID, sessionID string, memberRevision int64, read importartifact.ReadUpload,
) (importartifact.Result, error) {
	owner, ownerErr := parseID(ownerID)
	session, sessionErr := parseID(sessionID)
	if ownerErr != nil || sessionErr != nil || read == nil {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}
	if memberRevision <= 0 {
		return importartifact.Result{}, importartifact.ErrAuthorityUnavailable
	}

	target, err := u.checkTarget(ctx, account.OwnerID(owner), 0, importing.ID(session), memberRevision)
	if err != nil {
		return importartifact.Result{}, err
	}
	input, source, err := read(ctx)
	if err != nil {
		return importartifact.Result{}, err
	}
	content, err := validateUpload(input)
	if err != nil {
		return importartifact.Result{}, err
	}
	if source == nil {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}
	return u.storeUpload(ctx, target, input.Key, memberRevision, content, source)
}

func validateUpload(input importartifact.UploadInput) (importing.ArtifactContent, error) {
	if !idempotency.ValidKey(input.Key) {
		return importing.ArtifactContent{}, importartifact.ErrInvalidKey
	}
	if input.ByteSize > importing.MaxRawArtifactBytes {
		return importing.ArtifactContent{}, importartifact.ErrTooLarge
	}

	content := importing.ArtifactContent{
		Role: input.Role, ContentType: input.ContentType, ByteSize: input.ByteSize,
		SHA256: input.SHA256, DialectCandidate: input.DialectCandidate,
	}
	if !content.Valid() {
		return importing.ArtifactContent{}, importartifact.ErrInvalidArgument
	}
	return content, nil
}

func (u ArtifactUploader) checkTarget(ctx context.Context, owner account.OwnerID, parent book.ID, session importing.ID, revision int64) (persistence.ArtifactSession, error) {
	target, err := u.check(ctx, owner, parent, session, revision)
	if err != nil {
		return persistence.ArtifactSession{}, err
	}
	if target.Status != importing.Received {
		return persistence.ArtifactSession{}, importartifact.ErrStateConflict
	}
	return target, nil
}

func (u ArtifactUploader) storeUpload(
	ctx context.Context, target persistence.ArtifactSession, requestKey string, memberRevision int64,
	content importing.ArtifactContent, source io.Reader,
) (importartifact.Result, error) {
	if err := ctx.Err(); err != nil {
		return importartifact.Result{}, err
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
		Key: requestKey,
		Object: importartifact.VerifiedObject{
			OwnerID: strconv.FormatInt(int64(target.Owner), 10), BookID: strconv.FormatInt(int64(target.BookID), 10),
			SessionID: strconv.FormatInt(int64(target.ID), 10), ArtifactID: id, SessionGeneration: target.Generation,
			Role: content.Role, ContentType: content.ContentType, ByteSize: content.ByteSize, SHA256: content.SHA256,
			DialectCandidate: content.DialectCandidate, ObjectKey: object.Key, KeyVersion: object.KeyVersion, WrappedDEK: object.WrappedDEK,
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
