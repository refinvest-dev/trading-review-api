// Package normalization assembles the Worker ticks and the artifact read grants of
// admitted Normalization Runs. It borrows the pool and Runner of its caller (ADR-0008).
package normalization

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/granttoken"
	grantHTTP "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/http/artifactgrant"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/postgres"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// GrantOptions are startup-validated inputs. UnwrapDEK follows the upload contract: it returns an
// independently owned plaintext DEK for the decimal artifact ID.
type GrantOptions struct {
	Root           string
	StorageID      string
	MaxConcurrent  int
	UnwrapDEK      func(ctx context.Context, artifactID int64, version string, wrapped []byte) ([]byte, error)
	TokenSecret    []byte
	BaseURL        string
	RequestTimeout time.Duration
}

// Grants is the issuing capability and the handler for artifactgrant.RedemptionPath.
type Grants struct {
	Issue      artifactgrant.Issue
	Redemption http.Handler
	Close      func() error
}

// NewGrants binds grant issuance and redemption. It mounts no route; close releases the storage root.
func NewGrants(pool *pgxpool.Pool, runner *database.Runner, options GrantOptions) (Grants, error) {
	if pool == nil || runner == nil || options.RequestTimeout <= 0 {
		return Grants{}, artifactgrant.ErrInvalidArgument
	}
	tokens, err := granttoken.New(options.TokenSecret, options.BaseURL)
	if err != nil {
		return Grants{}, artifactgrant.ErrInvalidArgument
	}
	objects, err := rawlocal.OpenReader(options.Root, options.StorageID, options.MaxConcurrent, options.UnwrapDEK)
	if err != nil {
		return Grants{}, artifactgrant.ErrInvalidArgument
	}

	grants := store.NewGrants(pool)
	issuer, issuerErr := service.NewIssuer(grants, objects, tokens, runGrantRecording(pool, runner), time.Now)
	redeemer, redeemerErr := service.NewRedeemer(grants, objects, tokens, time.Now)
	if issuerErr != nil || redeemerErr != nil {
		_ = objects.Close()
		return Grants{}, artifactgrant.ErrInvalidArgument
	}

	return Grants{
		Issue: issuer.Execute, Redemption: grantHTTP.New(redeemer.Execute, options.RequestTimeout), Close: objects.Close,
	}, nil
}

func runGrantRecording(pool *pgxpool.Pool, runner *database.Runner) service.RunGrantRecording {
	return func(ctx context.Context, fn func(context.Context, port.ArtifactGrantStore) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.NewGrantStore(pool, scope))
		})
	}
}
