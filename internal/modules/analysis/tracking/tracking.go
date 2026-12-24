// Package tracking assembles following a confirmed Compute job until it ends (D13 of the analysis Worker
// design): polling it, renewing its input grants, starting its retries and cancelling it. It borrows the pool and
// Runner of its caller (ADR-0008) and starts no Worker.
package tracking

import (
	"context"
	"crypto/x509"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/adapter/compute"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// The defaults of D13-2. None of them is measured.
const (
	defaultRequestTimeout = 20 * time.Second
	defaultPollLease      = time.Minute
	defaultPollInterval   = 5 * time.Second
	// A lease has to outlast the two Compute calls of a poll that sends grants, and the transactions around them.
	leaseTimeouts = 3
)

type Options struct {
	Pool   *pgxpool.Pool
	Runner *database.Runner
	// BindSource is the Record capability that locks the Revision in a transaction of this feature.
	BindSource func(*database.Scope) record.LockSource

	Issue   inputgrant.Issue
	Restore preparation.Restore

	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)

	// Zero takes the default of each.
	RequestTimeout time.Duration
	PollLease      time.Duration
	PollInterval   time.Duration
}

// Tracking is one instance. Each tick takes at most one job, so the caller bounds how many are asked at once.
type Tracking struct {
	Poll      contract.Tick
	Cancel    contract.Tick
	CountHeld contract.CountHeld
	close     func()
}

// Close releases idle connections. It does not wait for running ticks.
func (t *Tracking) Close() {
	if t != nil && t.close != nil {
		t.close()
	}
}

func New(o Options) (*Tracking, error) {
	if o.RequestTimeout == 0 {
		o.RequestTimeout = defaultRequestTimeout
	}
	if o.PollLease == 0 {
		o.PollLease = defaultPollLease
	}
	if o.PollInterval == 0 {
		o.PollInterval = defaultPollInterval
	}
	if o.Pool == nil || o.Runner == nil || o.BindSource == nil || o.RequestTimeout < 0 || o.PollInterval < 0 ||
		o.PollLease < leaseTimeouts*o.RequestTimeout {
		return nil, contract.ErrInvalidArgument
	}

	compute, err := client.New(client.Options{
		Origin: o.ComputeOrigin, RootCAs: o.ComputeRootCAs, Credential: o.Credential, Timeout: o.RequestTimeout,
	})
	if err != nil {
		return nil, contract.ErrInvalidArgument
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Store, record.LockSource) error) error {
		return o.Runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), o.BindSource(scope))
		})
	}

	service, err := application.New(application.Dependencies{
		Queue: store.NewQueue(o.Pool), WithTx: withTx, Compute: compute, Issue: o.Issue, Restore: o.Restore,
		NewNonce: identity.RandomUUID, NewAttemptToken: identity.RandomUUID, NewUpdateKey: identity.RandomUUID,
		Jitter: rand.Float64,
	}, application.Settings{Lease: o.PollLease, Interval: o.PollInterval})
	if err != nil {
		compute.Close()
		return nil, err
	}

	return &Tracking{
		Poll: service.Poll, Cancel: service.Cancel, CountHeld: service.CountHeld, close: compute.Close,
	}, nil
}
