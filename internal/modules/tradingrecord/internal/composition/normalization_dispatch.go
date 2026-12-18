package composition

import (
	"context"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationdispatch"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NormalizationDispatchOptions are startup-validated inputs. Grants is the artifact grant issuing capability.
// Lease must outlast the grant issuance, one Compute call and the record transaction.
type NormalizationDispatchOptions struct {
	Grants         artifactgrant.Issue
	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	RequestTimeout time.Duration
	Lease          time.Duration
}

// NewNormalizationDispatcher binds one submit tick. It starts no Worker; close releases idle connections.
func NewNormalizationDispatcher(pool *pgxpool.Pool, runner *database.Runner, options NormalizationDispatchOptions) (
	normalizationdispatch.Tick, func(), error,
) {
	// The transition fence holds one connection while claim and record use another.
	if pool == nil || runner == nil || pool.Config().MaxConns < 2 || options.Lease < 2*options.RequestTimeout {
		return nil, nil, normalizationdispatch.ErrInvalidArgument
	}
	compute, err := client.New(client.Options{Origin: options.ComputeOrigin, RootCAs: options.ComputeRootCAs,
		Credential: options.Credential, Timeout: options.RequestTimeout})
	if err != nil {
		return nil, nil, normalizationdispatch.ErrInvalidArgument
	}

	dispatches := store.NewDispatches(pool)
	dispatcher, err := service.NewDispatcher(service.DispatcherDependencies{
		Permit: dispatches, Queue: dispatches, Record: runDispatchRecording(pool, runner),
		Grants: options.Grants, Compute: compute, Lease: options.Lease,
		Now: systemClock, NewNonce: randomUUID, Jitter: rand.Float64,
	})
	if err != nil {
		compute.Close()
		return nil, nil, normalizationdispatch.ErrInvalidArgument
	}

	tick := func(ctx context.Context) (bool, error) {
		handled, err := dispatcher.Execute(ctx)
		if errors.Is(err, service.ErrDispatchUnavailable) {
			err = normalizationdispatch.ErrUnavailable
		}
		return handled, err
	}
	return tick, compute.Close, nil
}

func runDispatchRecording(pool *pgxpool.Pool, runner *database.Runner) service.RunDispatchRecording {
	return func(ctx context.Context, fn func(context.Context, persistence.DispatchStore) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.NewDispatchStore(pool, scope))
		})
	}
}
