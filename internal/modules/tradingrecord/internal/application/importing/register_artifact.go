package importing

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type RunArtifactRegistration func(context.Context, account.OwnerID, func(context.Context, persistence.ImportArtifactStore) error) error

func RegisterArtifact(ctx context.Context, run RunArtifactRegistration, cmd importartifact.Command) (importartifact.Result, error) {
	object := cmd.Object
	owner, ownerErr := parseID(object.OwnerID)
	parent, parentErr := parseID(object.BookID)
	sessionID, sessionErr := parseID(object.SessionID)
	if ownerErr != nil || parentErr != nil || sessionErr != nil || object.ArtifactID <= 0 || object.SessionGeneration < 0 {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}
	if !idempotency.ValidKey(cmd.Key) {
		return importartifact.Result{}, importartifact.ErrInvalidKey
	}

	candidate := persistence.NewImportArtifact{
		ID: object.ArtifactID,
		Content: importing.ArtifactContent{
			Role: object.Role, ContentType: object.ContentType, ByteSize: object.ByteSize,
			SHA256: object.SHA256, DialectCandidate: object.DialectCandidate,
		},
		Object: importing.RawObject{Key: object.ObjectKey, KeyVersion: object.KeyVersion, WrappedDEK: object.WrappedDEK},
	}
	if !candidate.Content.Valid() || !candidate.Object.Valid() {
		return importartifact.Result{}, importartifact.ErrInvalidArgument
	}

	fp := framedFingerprint(object.SessionID, object.Role, object.SHA256, strconv.FormatInt(object.ByteSize, 10),
		object.ContentType, object.DialectCandidate)
	var result importartifact.Result
	err := run(ctx, account.OwnerID(owner), func(ctx context.Context, store persistence.ImportArtifactStore) error {
		session, err := store.LockArtifactSession(ctx, account.OwnerID(owner), book.ID(parent), importing.ID(sessionID))
		if err != nil {
			return err
		}
		if session.Status != importing.Received {
			return importartifact.ErrStateConflict
		}
		if session.Generation != object.SessionGeneration {
			return importartifact.ErrScopeChanged
		}

		claim, err := store.ClaimArtifactKey(ctx, session.Owner, cmd.Key, fp)
		if err != nil {
			return err
		}
		if !claim.New {
			result, err = replayArtifact(ctx, store, session.ID, candidate.Content, claim, fp)
			return err
		}

		result, err = occupyArtifactSlot(ctx, store, session, candidate, cmd.Key)
		return err
	})
	if err != nil {
		return importartifact.Result{}, err
	}

	return result, nil
}

func replayArtifact(ctx context.Context, store persistence.ImportArtifactStore, session importing.ID, content importing.ArtifactContent, claim persistence.ArtifactClaim, fingerprint string) (importartifact.Result, error) {
	if claim.ArtifactID <= 0 {
		return importartifact.Result{}, importartifact.ErrIntegrity
	}
	if claim.Fingerprint != fingerprint {
		return importartifact.Result{}, importartifact.ErrPayloadConflict
	}

	artifact, err := store.ArtifactByID(ctx, session, claim.ArtifactID)
	if err != nil {
		return importartifact.Result{}, err
	}
	if artifact == nil {
		return importartifact.Result{}, importartifact.ErrArtifactDeleted
	}
	if artifact.Role != content.Role || artifact.SHA256 != content.SHA256 {
		return importartifact.Result{}, importartifact.ErrIntegrity
	}

	return importartifact.Result{Artifact: *artifact}, nil
}

func occupyArtifactSlot(ctx context.Context, store persistence.ImportArtifactStore, session persistence.ArtifactSession, candidate persistence.NewImportArtifact, key string) (importartifact.Result, error) {
	artifact, err := store.ArtifactByRole(ctx, session.ID, candidate.Content.Role)
	if err != nil {
		return importartifact.Result{}, err
	}

	created := artifact == nil
	id := candidate.ID
	if created {
		artifact, err = insertAndReadArtifact(ctx, store, session, candidate)
		if err != nil {
			return importartifact.Result{}, err
		}
	} else {
		if artifact.SHA256 != candidate.Content.SHA256 {
			return importartifact.Result{}, importartifact.ErrRoleConflict
		}
		if artifact.RetentionStatus != "ACTIVE" {
			return importartifact.Result{}, importartifact.ErrArtifactDeleted
		}
		id, err = parseID(artifact.ID)
		if err != nil {
			return importartifact.Result{}, importartifact.ErrIntegrity
		}
	}

	if err := store.CompleteArtifactKey(ctx, session.Owner, key, id); err != nil {
		return importartifact.Result{}, err
	}

	return importartifact.Result{Artifact: *artifact, Created: created}, nil
}

func insertAndReadArtifact(ctx context.Context, store persistence.ImportArtifactStore, session persistence.ArtifactSession, candidate persistence.NewImportArtifact) (*importsession.ArtifactView, error) {
	if err := store.InsertArtifact(ctx, session, candidate); err != nil {
		return nil, err
	}
	artifact, err := store.ArtifactByID(ctx, session.ID, candidate.ID)
	if err != nil {
		return nil, err
	}
	if artifact == nil {
		return nil, importartifact.ErrIntegrity
	}
	return artifact, nil
}
