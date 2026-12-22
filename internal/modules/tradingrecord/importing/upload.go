package importing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	dbStore "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// LocalUploadOptions injects a protected key provider and a private local root.
// WrapDEK and UnwrapDEK use the Core envelope with decimal artifact ID AAD. The
// provider must not retain the plaintext passed to WrapDEK and must return an
// independently owned plaintext DEK from UnwrapDEK.
type LocalUploadOptions struct {
	Root           string
	MaxConcurrent  int
	CandidateTTL   time.Duration
	NextID         func(context.Context) (int64, error)
	WrapDEK        func(ctx context.Context, artifactID int64, dek []byte) (version string, wrapped []byte, err error)
	UnwrapDEK      func(ctx context.Context, artifactID int64, version string, wrapped []byte) ([]byte, error)
	ObserveCleanup func(error)
}

// NewLocalUploader connects local storage to Member-fenced registration.
// It installs no public route, wrapping key, supervisor or storage directory.
func NewLocalUploader(pool *pgxpool.Pool, runner *database.Runner, options LocalUploadOptions) (importartifact.UploadCapabilities, error) {
	return newLocalUploader(pool, runner, options, "")
}

// PrepareLocalUploader opens a provisioned root and verifies the upload DB dependencies.
// The caller must join active uploads before closing the capability.
func PrepareLocalUploader(ctx context.Context, pool *pgxpool.Pool, runner *database.Runner,
	storageID string, options LocalUploadOptions,
) (importartifact.UploadCapabilities, error) {
	if storageID == "" || pool == nil || runner == nil {
		return importartifact.UploadCapabilities{}, importartifact.ErrInvalidArgument
	}
	if err := dbStore.CheckUpload(ctx, pool); err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	return newLocalUploader(pool, runner, options, storageID)
}

func newLocalUploader(pool *pgxpool.Pool, runner *database.Runner, options LocalUploadOptions, storageID string) (importartifact.UploadCapabilities, error) {
	if options.NextID == nil || options.ObserveCleanup == nil || options.CandidateTTL < time.Microsecond {
		return importartifact.UploadCapabilities{}, importartifact.ErrInvalidArgument
	}
	if pool == nil || runner == nil {
		return importartifact.UploadCapabilities{}, importartifact.ErrUnavailable
	}
	var local *rawlocal.Store
	var err error
	if storageID == "" {
		local, err = rawlocal.Open(options.Root, options.MaxConcurrent, options.WrapDEK, options.UnwrapDEK, options.ObserveCleanup)
	} else {
		local, err = rawlocal.OpenPrepared(options.Root, storageID, options.MaxConcurrent, options.WrapDEK, options.UnwrapDEK, options.ObserveCleanup)
	}
	if err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	journal := dbStore.NewRawUploadJournal(pool, runner, local.StorageID(), options.CandidateTTL)
	register, err := newArtifactRegistrar(pool, runner, &journal)
	if err != nil {
		_ = local.Close()
		return importartifact.UploadCapabilities{}, err
	}
	check := func(ctx context.Context, owner account.OwnerID, bookID book.ID, sessionID domain.ID, memberRevision int64) (port.ArtifactSession, error) {
		var target port.ArtifactSession
		var lookupErr error
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			lookupErr = dbStore.LockUploadMember(ctx, pool, scope, int64(owner), memberRevision)
			if lookupErr != nil {
				return lookupErr
			}

			store := dbStore.New(pool, scope)
			if bookID == 0 {
				bookID, lookupErr = store.ArtifactBook(ctx, owner, sessionID)
				if lookupErr != nil {
					return lookupErr
				}
			}
			target, lookupErr = store.LockArtifactSession(ctx, owner, bookID, sessionID)
			return lookupErr
		})
		switch {
		case err == nil:
			return target, nil
		case errors.Is(err, database.ErrRollbackCleanup):
			return port.ArtifactSession{}, importartifact.ErrUnavailable
		case lookupErr != nil:
			return port.ArtifactSession{}, lookupErr
		case ctx.Err() != nil:
			return port.ArtifactSession{}, ctx.Err()
		default:
			return port.ArtifactSession{}, importartifact.ErrUnavailable
		}
	}

	app := service.NewArtifactUploader(check, options.NextID, local, journal, register, options.ObserveCleanup)
	return importartifact.UploadCapabilities{
		Upload: app.Upload, UploadSession: app.UploadSession, RecoverCandidates: app.RecoverCandidates,
		SweepDiscarded: local.SweepDiscarded, Close: local.Close,
	}, nil
}
