package composition

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	importhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/importsession"
	dbStore "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewImportArtifactUploadHTTP(
	pool *pgxpool.Pool, runner *database.Runner, admission OwnerAdmissionOptions, options LocalArtifactUploadOptions,
) (http.Handler, func() error, error) {
	local, err := NewLocalImportArtifactUploader(pool, runner, options)
	if err != nil {
		return nil, nil, err
	}

	admission.UploadArtifact = local.UploadSession
	for i, caller := range admission.Callers {
		admission.Callers[i] = OwnerAdmissionCaller{
			ID: caller.ID, Credentials: caller.Credentials, UploadArtifactAllowed: caller.UploadArtifactAllowed,
		}
	}
	gate, close, err := prepareOwnerAdmission(admission)
	if err != nil {
		_ = local.Close()
		return nil, nil, owneradmission.ErrConfig
	}
	handler, err := importhttp.New(importhttp.Options{Timeout: admission.RequestTimeout, Upload: gate.UploadImportArtifactInput})
	if err != nil {
		close()
		_ = local.Close()
		return nil, nil, err
	}
	return handler, func() error {
		close()
		return local.Close()
	}, nil
}

// LocalArtifactUploadOptions injects a protected key provider and a private local root.
// WrapDEK and UnwrapDEK use the Core envelope with decimal artifact ID AAD. The
// provider must not retain the plaintext passed to WrapDEK and must return an
// independently owned plaintext DEK from UnwrapDEK.
type LocalArtifactUploadOptions struct {
	Root           string
	MaxConcurrent  int
	CandidateTTL   time.Duration
	NextID         func(context.Context) (int64, error)
	WrapDEK        func(ctx context.Context, artifactID int64, dek []byte) (version string, wrapped []byte, err error)
	UnwrapDEK      func(ctx context.Context, artifactID int64, version string, wrapped []byte) ([]byte, error)
	ObserveCleanup func(error)
}

func NewLocalImportArtifactUploader(pool *pgxpool.Pool, runner *database.Runner, options LocalArtifactUploadOptions) (importartifact.UploadCapabilities, error) {
	return newLocalImportArtifactUploader(pool, runner, options, "")
}

func PrepareLocalImportArtifactUploader(ctx context.Context, pool *pgxpool.Pool, runner *database.Runner,
	storageID string, options LocalArtifactUploadOptions,
) (importartifact.UploadCapabilities, error) {
	if storageID == "" || pool == nil || runner == nil {
		return importartifact.UploadCapabilities{}, importartifact.ErrInvalidArgument
	}
	if err := dbStore.CheckUpload(ctx, pool); err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	return newLocalImportArtifactUploader(pool, runner, options, storageID)
}

func newLocalImportArtifactUploader(pool *pgxpool.Pool, runner *database.Runner, options LocalArtifactUploadOptions, storageID string) (importartifact.UploadCapabilities, error) {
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
	register, err := newImportArtifactRegistrar(pool, runner, &journal)
	if err != nil {
		_ = local.Close()
		return importartifact.UploadCapabilities{}, err
	}
	check := func(ctx context.Context, owner account.OwnerID, bookID book.ID, sessionID importing.ID, memberRevision int64) (persistence.ArtifactSession, error) {
		var target persistence.ArtifactSession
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
			return persistence.ArtifactSession{}, importartifact.ErrUnavailable
		case lookupErr != nil:
			return persistence.ArtifactSession{}, lookupErr
		case ctx.Err() != nil:
			return persistence.ArtifactSession{}, ctx.Err()
		default:
			return persistence.ArtifactSession{}, importartifact.ErrUnavailable
		}
	}

	app := service.NewArtifactUploader(check, options.NextID, local, journal, register, options.ObserveCleanup)
	return importartifact.UploadCapabilities{
		Upload: app.Upload, UploadSession: app.UploadSession, RecoverCandidates: app.RecoverCandidates,
		SweepDiscarded: local.SweepDiscarded, Close: local.Close,
	}, nil
}
