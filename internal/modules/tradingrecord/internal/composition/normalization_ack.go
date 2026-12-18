package composition

import (
	"context"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationack"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/normalization"
)

// NormalizationAckOptions are startup-validated inputs. Lease must outlast the Compute call.
type NormalizationAckOptions struct {
	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	RequestTimeout time.Duration
	Lease          time.Duration
}

// NewNormalizationAcknowledger binds one delivery tick. It starts no Worker; close releases idle connections.
func NewNormalizationAcknowledger(pool *pgxpool.Pool, options NormalizationAckOptions) (
	normalizationack.Tick, func(), error,
) {
	if pool == nil || options.Lease < 2*options.RequestTimeout {
		return nil, nil, normalizationack.ErrInvalidArgument
	}
	compute, err := client.New(client.Options{Origin: options.ComputeOrigin, RootCAs: options.ComputeRootCAs,
		Credential: options.Credential, Timeout: options.RequestTimeout})
	if err != nil {
		return nil, nil, normalizationack.ErrInvalidArgument
	}
	acknowledger, err := service.NewAcknowledger(service.AcknowledgerDependencies{
		Store: store.NewAcknowledgements(pool), Compute: compute, Lease: options.Lease,
		Now: systemClock, NewID: randomUUID, Jitter: rand.Float64,
	})
	if err != nil {
		compute.Close()
		return nil, nil, normalizationack.ErrInvalidArgument
	}

	tick := func(ctx context.Context) (bool, error) {
		handled, err := acknowledger.Execute(ctx)
		if errors.Is(err, service.ErrAcknowledgeUnavailable) {
			err = normalizationack.ErrUnavailable
		}
		return handled, err
	}
	return tick, compute.Close, nil
}
