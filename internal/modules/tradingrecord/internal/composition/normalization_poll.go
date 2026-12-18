package composition

import (
	"context"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationpoll"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NormalizationPollOptions are startup-validated inputs. Grants is the artifact grant issuing capability. Lease
// must outlast a status call, the grant issuance, an update call and the record transactions.
type NormalizationPollOptions struct {
	Grants         artifactgrant.Issue
	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	RequestTimeout time.Duration
	Lease          time.Duration
	// Interval is the wait between two successful polls of one job.
	Interval time.Duration
}

// NewNormalizationPoller binds one poll tick. It starts no Worker; close releases idle connections.
func NewNormalizationPoller(pool *pgxpool.Pool, runner *database.Runner, options NormalizationPollOptions) (
	normalizationpoll.Tick, func(), error,
) {
	if pool == nil || runner == nil || options.Lease < 3*options.RequestTimeout {
		return nil, nil, normalizationpoll.ErrInvalidArgument
	}
	compute, err := client.New(client.Options{Origin: options.ComputeOrigin, RootCAs: options.ComputeRootCAs,
		Credential: options.Credential, Timeout: options.RequestTimeout})
	if err != nil {
		return nil, nil, normalizationpoll.ErrInvalidArgument
	}

	poller, err := service.NewPoller(service.PollerDependencies{
		Queue: store.NewPolls(pool), Record: runPollRecording(pool, runner),
		Grants: options.Grants, Compute: compute, Lease: options.Lease, Interval: options.Interval,
		Now: systemClock, NewID: randomUUID, Jitter: rand.Float64,
	})
	if err != nil {
		compute.Close()
		return nil, nil, normalizationpoll.ErrInvalidArgument
	}

	tick := func(ctx context.Context) (bool, error) {
		handled, err := poller.Execute(ctx)
		if errors.Is(err, service.ErrPollUnavailable) {
			err = normalizationpoll.ErrUnavailable
		}
		return handled, err
	}
	return tick, compute.Close, nil
}

func runPollRecording(pool *pgxpool.Pool, runner *database.Runner) service.RunPollRecording {
	return func(ctx context.Context, fn func(context.Context, persistence.PollStore) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.NewPollStore(pool, scope))
		})
	}
}
