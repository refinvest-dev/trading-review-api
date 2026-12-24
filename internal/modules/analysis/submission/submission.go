// Package submission assembles taking an admitted Run to a confirmed Compute job (D9 of the analysis Worker
// design). It borrows the pool and Runner of its caller (ADR-0008) and starts no Worker.
package submission

import (
	"context"
	"crypto/x509"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/adapter/compute"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// The defaults of D9-4 and of the result size. None of them is measured.
const (
	defaultRequestTimeout  = 20 * time.Second
	defaultPrepareLease    = 15 * time.Minute
	defaultSubmitLease     = time.Minute
	defaultMaxPayloadBytes = 100 << 20
	// A lease has to outlast the grant issue, one Compute call and the write that follows.
	leaseTimeouts = 3
)

type Options struct {
	Pool   *pgxpool.Pool
	Runner *database.Runner
	// BindSource is the Record capability that locks the Revision in a transaction of this feature.
	BindSource func(*database.Scope) record.LockSource

	Prepare preparation.Prepare
	Restore preparation.Restore
	Issue   inputgrant.Issue

	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)

	// Zero takes the default of each.
	RequestTimeout  time.Duration
	PrepareLease    time.Duration
	SubmitLease     time.Duration
	MaxPayloadBytes int64
}

// Submission is one instance of both stages. Each tick takes at most one Run, so the caller bounds how many
// run at once; preparation is slow and submission short, and they are driven apart.
type Submission struct {
	Prepare   contract.Tick
	Submit    contract.Tick
	CountHeld contract.CountHeld
	close     func()
}

// Close releases idle connections. It does not wait for running ticks.
func (s *Submission) Close() {
	if s != nil && s.close != nil {
		s.close()
	}
}

func New(o Options) (*Submission, error) {
	if o.RequestTimeout == 0 {
		o.RequestTimeout = defaultRequestTimeout
	}
	if o.PrepareLease == 0 {
		o.PrepareLease = defaultPrepareLease
	}
	if o.SubmitLease == 0 {
		o.SubmitLease = defaultSubmitLease
	}
	if o.MaxPayloadBytes == 0 {
		o.MaxPayloadBytes = defaultMaxPayloadBytes
	}
	if o.Pool == nil || o.Runner == nil || o.BindSource == nil || o.RequestTimeout < 0 || o.MaxPayloadBytes < 0 ||
		o.PrepareLease < leaseTimeouts*o.RequestTimeout || o.SubmitLease < leaseTimeouts*o.RequestTimeout {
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
		Queue: store.NewQueue(o.Pool), WithTx: withTx,
		Prepare: o.Prepare, Restore: o.Restore, Issue: o.Issue, Compute: compute,
		NewNonce: identity.RandomUUID, NewAttemptToken: identity.RandomUUID, Jitter: rand.Float64,
	}, application.Settings{
		PrepareLease: o.PrepareLease, SubmitLease: o.SubmitLease, MaxPayloadBytes: o.MaxPayloadBytes,
	})
	if err != nil {
		compute.Close()
		return nil, err
	}

	return &Submission{
		Prepare: service.Prepare, Submit: service.Submit, CountHeld: service.CountHeld, close: compute.Close,
	}, nil
}
