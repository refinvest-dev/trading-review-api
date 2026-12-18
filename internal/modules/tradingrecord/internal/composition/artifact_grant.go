package composition

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	grantHTTP "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/granttoken"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ArtifactGrantOptions are startup-validated inputs. UnwrapDEK follows the upload contract: it returns an
// independently owned plaintext DEK for the decimal artifact ID.
type ArtifactGrantOptions struct {
	Root           string
	StorageID      string
	MaxConcurrent  int
	UnwrapDEK      func(ctx context.Context, artifactID int64, version string, wrapped []byte) ([]byte, error)
	TokenSecret    []byte
	BaseURL        string
	RequestTimeout time.Duration
}

// NewArtifactGrants binds grant issuance and redemption. It mounts no route; close releases the storage root.
func NewArtifactGrants(pool *pgxpool.Pool, runner *database.Runner, options ArtifactGrantOptions) (
	artifactgrant.Issue, http.Handler, func() error, error,
) {
	if pool == nil || runner == nil || options.RequestTimeout <= 0 {
		return nil, nil, nil, artifactgrant.ErrInvalidArgument
	}
	tokens, err := granttoken.New(options.TokenSecret, options.BaseURL)
	if err != nil {
		return nil, nil, nil, artifactgrant.ErrInvalidArgument
	}
	objects, err := rawlocal.OpenReader(options.Root, options.StorageID, options.MaxConcurrent, options.UnwrapDEK)
	if err != nil {
		return nil, nil, nil, artifactgrant.ErrInvalidArgument
	}

	grants := store.NewGrants(pool)
	issuer, issuerErr := service.NewIssuer(grants, objects, tokens, runGrantRecording(pool, runner), systemClock)
	redeemer, redeemerErr := service.NewRedeemer(grants, objects, tokens, systemClock)
	if issuerErr != nil || redeemerErr != nil {
		_ = objects.Close()
		return nil, nil, nil, artifactgrant.ErrInvalidArgument
	}

	return issuer.Execute, grantHTTP.New(redeemer.Execute, options.RequestTimeout), objects.Close, nil
}

func runGrantRecording(pool *pgxpool.Pool, runner *database.Runner) service.RunGrantRecording {
	return func(ctx context.Context, fn func(context.Context, persistence.ArtifactGrantStore) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.NewGrantStore(pool, scope))
		})
	}
}
