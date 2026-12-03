package composition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	dbStore "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// LocalArtifactUploadOptions injects a protected key provider and a private local root.
// WrapDEK and UnwrapDEK use the Core envelope with decimal artifact ID AAD. The
// provider must not retain the plaintext passed to WrapDEK and must return an
// independently owned plaintext DEK from UnwrapDEK.
type LocalArtifactUploadOptions struct {
	Root           string
	MaxConcurrent  int
	NextID         func(context.Context) (int64, error)
	WrapDEK        func(ctx context.Context, artifactID int64, dek []byte) (version string, wrapped []byte, err error)
	UnwrapDEK      func(ctx context.Context, artifactID int64, version string, wrapped []byte) ([]byte, error)
	ObserveCleanup func(error)
}

func NewLocalImportArtifactUploader(pool *pgxpool.Pool, runner *database.Runner, options LocalArtifactUploadOptions) (importartifact.UploadCapabilities, error) {
	if options.NextID == nil || options.ObserveCleanup == nil {
		return importartifact.UploadCapabilities{}, importartifact.ErrInvalidArgument
	}
	register, err := NewImportArtifactRegistrar(pool, runner)
	if err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	local, err := rawlocal.Open(options.Root, options.MaxConcurrent, options.WrapDEK, options.UnwrapDEK, options.ObserveCleanup)
	if err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	check := func(ctx context.Context, owner account.OwnerID, bookID book.ID, sessionID importing.ID) (persistence.ArtifactSession, error) {
		var target persistence.ArtifactSession
		var lookupErr error
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			target, lookupErr = dbStore.New(pool, scope).LockArtifactSession(ctx, owner, bookID, sessionID)
			return lookupErr
		})
		switch {
		case err == nil:
			return target, nil
		case errors.Is(err, database.ErrRollbackCleanup):
			return persistence.ArtifactSession{}, importartifact.ErrUnavailable
		case lookupErr != nil:
			return persistence.ArtifactSession{}, lookupErr
		case ctx.Err() != nil:
			return persistence.ArtifactSession{}, ctx.Err()
		default:
			return persistence.ArtifactSession{}, importartifact.ErrUnavailable
		}
	}

	app := service.NewArtifactUploader(check, options.NextID, local, register, options.ObserveCleanup)
	return importartifact.UploadCapabilities{Upload: app.Upload, SweepDiscarded: local.SweepDiscarded, Close: local.Close}, nil
}
