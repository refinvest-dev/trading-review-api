package normalization

import (
	"context"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationresult"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/compute"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/postgres"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// ResultOptions are startup-validated inputs. WorkspaceRoot is the Run workspace that deletion
// also purges. Lease must outlast a descriptor call, two payload transfers and the staging of the rows.
type ResultOptions struct {
	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	// RequestTimeout bounds the descriptor call; a payload transfer may take twenty times as long.
	RequestTimeout time.Duration
	Lease          time.Duration
	WorkspaceRoot  string
}

// NewReceiver binds one tick that receives, verifies and publishes. It starts no Worker; close releases the workspace and idle
// connections.
func NewReceiver(pool *pgxpool.Pool, runner *database.Runner, options ResultOptions) (
	normalizationresult.Tick, func(), error,
) {
	if pool == nil || runner == nil || options.Lease < 45*options.RequestTimeout {
		return nil, nil, normalizationresult.ErrInvalidArgument
	}
	compute, err := client.New(client.Options{Origin: options.ComputeOrigin, RootCAs: options.ComputeRootCAs,
		Credential: options.Credential, Timeout: options.RequestTimeout})
	if err != nil {
		return nil, nil, normalizationresult.ErrInvalidArgument
	}
	spools, err := workspace.Open(options.WorkspaceRoot)
	if err != nil {
		compute.Close()
		return nil, nil, normalizationresult.ErrInvalidArgument
	}
	closeAll := func() {
		compute.Close()
		spools.Close()
	}

	results := store.NewResults(pool)
	receiver, err := service.NewReceiver(service.ReceiverDependencies{
		Queue: results, Stages: results, Record: runResultRecording(pool, runner),
		Compute: compute, Spools: spools, Lease: options.Lease,
		Now: time.Now, NewID: identity.RandomUUID, Jitter: rand.Float64,
	})
	if err != nil {
		closeAll()
		return nil, nil, normalizationresult.ErrInvalidArgument
	}

	tick := func(ctx context.Context) (bool, error) {
		handled, err := receiver.Execute(ctx)
		if errors.Is(err, service.ErrReceiveUnavailable) {
			err = normalizationresult.ErrUnavailable
		}
		return handled, err
	}
	return tick, closeAll, nil
}

func runResultRecording(pool *pgxpool.Pool, runner *database.Runner) service.RunResultRecording {
	return func(ctx context.Context, fn func(context.Context, port.ResultStore) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.NewResultStore(pool, scope))
		})
	}
}
