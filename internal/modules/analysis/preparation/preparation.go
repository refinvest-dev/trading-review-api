// Package preparation assembles the preparation of analysis inputs (D8, D9): it builds both files of an
// admitted Run, keeps them encrypted and binds them to the Run. It borrows the pool and Runner of its caller
// (ADR-0008) and installs no route or Worker.
package preparation

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/adapter/filestore"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const (
	// defaultMaxBytes is the limit of one input file, the same as Core's default.
	defaultMaxBytes = 100 << 20
	// maxMaxBytes is Compute's default input limit. A larger file could never be sent.
	maxMaxBytes   = 512 << 20
	maxConcurrent = 16
)

type Options struct {
	Pool   *pgxpool.Pool
	Runner *database.Runner
	// BindSource is the Record capability that locks the Revision in the preparation transaction.
	BindSource func(*database.Scope) record.LockSource
	Build      analyticsinput.Build
	// Guard is the Record capability that keeps writers and the deletion of a Revision apart.
	Guard revisionfiles.Guard
	// Root is the existing directory that only this service writes input files to.
	Root string
	// WrapDEK and UnwrapDEK protect the data key of a file with a key that is not stored with the data.
	WrapDEK   func(ctx context.Context, context string, dek []byte) (version string, wrapped []byte, err error)
	UnwrapDEK func(ctx context.Context, context, version string, wrapped []byte) ([]byte, error)
	// MaxBytes limits the plaintext of each file; zero takes the default.
	MaxBytes int64
	// MaxConcurrent limits the preparations that hold both files in memory; zero means one.
	MaxConcurrent int
}

type Preparation struct {
	Prepare          contract.Prepare
	Restore          contract.Restore
	SweepTemporaries contract.SweepTemporaries
	close            func()
}

// Close releases the input root. It does not wait for running calls.
func (p *Preparation) Close() {
	if p != nil && p.close != nil {
		p.close()
	}
}

func New(o Options) (*Preparation, error) {
	if o.MaxBytes == 0 {
		o.MaxBytes = defaultMaxBytes
	}
	if o.MaxConcurrent == 0 {
		o.MaxConcurrent = 1
	}
	if o.Pool == nil || o.Runner == nil || o.BindSource == nil || o.MaxBytes < 0 || o.MaxBytes > maxMaxBytes ||
		o.MaxConcurrent < 0 || o.MaxConcurrent > maxConcurrent {
		return nil, contract.ErrUnavailable
	}

	files, err := filestore.Open(o.Root, filestore.Keys{Wrap: o.WrapDEK, Unwrap: o.UnwrapDEK})
	if err != nil {
		return nil, contract.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Store, record.LockSource) error) error {
		return txError(o.Runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), o.BindSource(scope))
		}))
	}

	service, err := application.New(
		application.Dependencies{WithTx: withTx, Build: o.Build, Files: files, Guard: o.Guard},
		o.MaxBytes, o.MaxConcurrent,
	)
	if err != nil {
		files.Close()
		return nil, err
	}

	return &Preparation{
		Prepare: service.Prepare, Restore: service.Restore, SweepTemporaries: service.Sweep, close: files.Close,
	}, nil
}

// txError marks a commit that may have happened. Everything else returns as it is, so the application keeps
// its own outcomes.
func txError(err error) error {
	switch {
	case errors.Is(err, database.ErrCommitUnknown):
		return errors.Join(contract.ErrOutcomeUnknown, database.ErrCommitUnknown)
	case errors.Is(err, database.ErrRollbackCleanup):
		return contract.ErrUnavailable
	default:
		return err
	}
}
