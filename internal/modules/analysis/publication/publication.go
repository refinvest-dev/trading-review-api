// Package publication assembles receiving the result of a completed Compute job, publishing it and acknowledging it
// (D14 of the analysis Worker design). It borrows the pool and Runner of its caller (ADR-0008) and starts no Worker.
package publication

import (
	"context"
	"crypto/x509"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	client "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/adapter/compute"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// ShortLease is of one publication transaction, or of one acknowledgement. A Worker gives their ticks no more time.
const ShortLease = time.Minute

// The defaults. engineering/ANALYSIS_PIPELINE_VERIFICATION.md says what was measured.
const (
	defaultRequestTimeout  = 20 * time.Second
	defaultTransferTimeout = 5 * time.Minute
	defaultLease           = 15 * time.Minute

	// An acknowledgement has to outlast its request twice.
	leaseRequests = 2

	// One staging transaction writes at most 4 MiB of payload or this many index rows.
	chunkBatch = 4
	rowBatch   = 2000
	pageSize   = analyticsrevision.MaxPageSize
	// A lease has to outlast the download, and as long again for verifying and staging what it brought.
	leaseTransfers = 2
)

type Options struct {
	Pool   *pgxpool.Pool
	Runner *database.Runner
	// BindSource is the Record capability that locks the Revision in a transaction of this feature, and BindLatest
	// the one that moves the latest analysis pointer of the locked Book.
	BindSource func(*database.Scope) record.LockSource
	BindLatest func(*database.Scope) record.LatestAnalysis
	Revisions  analyticsrevision.Reader
	Spools     revisionfiles.CreateSpool
	// NewResultID allocates the ID of a stored result. It is called outside a transaction.
	NewResultID func(context.Context) (int64, error)

	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)

	// Zero takes the default of each. RequestTimeout is at most half of the lease of an acknowledgement.
	RequestTimeout  time.Duration
	TransferTimeout time.Duration
	Lease           time.Duration
}

// Publication is one instance. Each Receive holds the IDs of one result and one payload on disk, so the caller
// bounds how many run at once.
type Publication struct {
	Receive     contract.Tick
	Publish     contract.Tick
	Acknowledge contract.Tick
	close       func()
}

// Close releases idle connections. It does not wait for running ticks.
func (p *Publication) Close() {
	if p != nil && p.close != nil {
		p.close()
	}
}

func New(o Options) (*Publication, error) {
	if o.RequestTimeout == 0 {
		o.RequestTimeout = defaultRequestTimeout
	}
	if o.TransferTimeout == 0 {
		o.TransferTimeout = defaultTransferTimeout
	}
	if o.Lease == 0 {
		o.Lease = defaultLease
	}
	if o.Pool == nil || o.Runner == nil || o.BindSource == nil || o.BindLatest == nil ||
		o.Lease < leaseTransfers*o.TransferTimeout || ShortLease < leaseRequests*o.RequestTimeout {
		return nil, contract.ErrInvalidArgument
	}

	compute, err := client.New(client.Options{
		Origin: o.ComputeOrigin, RootCAs: o.ComputeRootCAs, Credential: o.Credential,
		Timeout: o.RequestTimeout, TransferTimeout: o.TransferTimeout,
	})
	if err != nil {
		return nil, contract.ErrInvalidArgument
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Store, port.Record) error) error {
		return o.Runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), port.Record{Lock: o.BindSource(scope), Latest: o.BindLatest(scope)})
		})
	}

	service, err := application.New(application.Dependencies{
		Queue: store.NewQueue(o.Pool), WithTx: withTx, Compute: compute,
		Outbox: store.NewAcknowledgements(o.Pool), Spools: o.Spools, Revisions: o.Revisions,
		NewResultID: o.NewResultID, NewNonce: identity.RandomUUID, Jitter: rand.Float64,
	}, application.Settings{
		Lease: o.Lease, ShortLease: ShortLease, PageSize: pageSize, ChunkBatch: chunkBatch, RowBatch: rowBatch,
	})
	if err != nil {
		compute.Close()
		return nil, err
	}

	return &Publication{
		Receive: service.Receive, Publish: service.Publish, Acknowledge: service.Acknowledge, close: compute.Close,
	}, nil
}
