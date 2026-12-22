package deletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/compute"
	postgres "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/artifactdeletion"
	application "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/application/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewRawArtifact prepares in-process admission. lockMember must recheck the
// Raw-only authority revision and hold its Member lock in the supplied Tx.
func NewRawArtifact(
	pool *pgxpool.Pool,
	runner *database.Runner,
	lockMember func(context.Context, *database.Scope, int64, int64) error,
) (artifactdelete.Execute, error) {
	if pool == nil || runner == nil || lockMember == nil {
		return nil, artifactdelete.ErrUnavailable
	}

	run := func(ctx context.Context, owner, revision int64, admit func(context.Context, port.RawArtifactDeletionStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if err := lockMember(ctx, scope, owner, revision); err != nil {
				return rawArtifactAuthorityError(err)
			}

			return admit(ctx, postgres.New(pool, scope))
		})
		if errors.Is(err, database.ErrCommitUnknown) {
			return errors.Join(artifactdelete.ErrOutcomeUnknown, database.ErrCommitUnknown)
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01") {
			return artifactdelete.ErrConcurrent
		}

		return err
	}

	return application.NewRawArtifactDeletion(run), nil
}

// NewRawArtifactAuthorized prepares the HTTP-facing admission. The request ID is
// allocated only after replay and the live target are checked.
func NewRawArtifactAuthorized(
	pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error),
) (artifactdelete.ExecuteAuthorized, error) {
	if nextID == nil {
		return nil, artifactdelete.ErrUnavailable
	}
	execute, err := NewRawArtifact(pool, runner,
		func(ctx context.Context, scope *database.Scope, owner, revision int64) error {
			return LockRawArtifactMember(ctx, pool, scope, owner, revision)
		})
	if err != nil {
		return nil, err
	}

	return application.WithPreparedRequestID(execute, nextID), nil
}

// LockRawArtifactMember takes the Auth-owned Member lock for Raw-only DELETE in
// the supplied Tx. The function is created by Auth, not by this module.
func LockRawArtifactMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	return postgres.LockMember(ctx, pool, scope, owner, revision)
}

func rawArtifactAuthorityError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, artifactdelete.ErrAuthorityDenied):
		return artifactdelete.ErrAuthorityDenied
	default:
		return artifactdelete.ErrAuthorityUnavailable
	}
}

// NewRawArtifactExecution prepares the in-process execution steps. Each step has
// its own transaction and can be used without an HTTP admission path.
func NewRawArtifactExecution(pool *pgxpool.Pool, runner *database.Runner) (artifactdelete.Execution, error) {
	if pool == nil || runner == nil {
		return artifactdelete.Execution{}, artifactdelete.ErrUnavailable
	}

	return artifactdelete.Execution{
		Claim:             rawExecutionTx(pool, runner, (*postgres.Store).ClaimExecution),
		BeginCancellation: rawExecutionTx(pool, runner, (*postgres.Store).BeginCancellation),
		PlanNormalization: rawExecutionTx(pool, runner, (*postgres.Store).PlanNormalization),
		FinishNormalization: func(ctx context.Context, lease artifactdelete.Lease, receipt artifactdelete.NormalizationReceipt) error {
			write := rawExecutionTx(pool, runner, func(store *postgres.Store, ctx context.Context, lease artifactdelete.Lease) (struct{}, error) {
				return struct{}{}, store.FinishNormalization(ctx, lease, receipt)
			})
			_, err := write(ctx, lease)
			return err
		},
		VerifyComputeRuntime: rawExecutionTx(pool, runner, (*postgres.Store).VerifyComputeRuntime),
		BeginPrimaryPurge:    rawExecutionTx(pool, runner, (*postgres.Store).BeginPrimaryPurge),
		BeginObjectPurge:     rawExecutionTx(pool, runner, (*postgres.Store).BeginObjectPurge),
		PlanRawObject:        rawExecutionTx(pool, runner, (*postgres.Store).PlanRawObject),
		VerifyRawObjects:     rawExecutionTx(pool, runner, (*postgres.Store).VerifyRawObjects),
		FinishRawObject: func(ctx context.Context, lease artifactdelete.Lease, target artifactdelete.RawObjectTarget, result artifactdelete.CopyResult) error {
			write := rawExecutionTx(pool, runner, func(store *postgres.Store, ctx context.Context, lease artifactdelete.Lease) (struct{}, error) {
				return struct{}{}, store.FinishRawObject(ctx, lease, target, result)
			})
			_, err := write(ctx, lease)
			return err
		},
		VerifyRawKeys:         rawExecutionTx(pool, runner, (*postgres.Store).VerifyRawKeys),
		Complete:              rawExecutionTx(pool, runner, (*postgres.Store).Complete),
		PlanCopy:              rawExecutionTx(pool, runner, (*postgres.Store).PlanCopy),
		VerifyTemporaryCopies: rawExecutionTx(pool, runner, (*postgres.Store).VerifyTemporaryCopies),
		FinishCopy: func(ctx context.Context, lease artifactdelete.Lease, target artifactdelete.CopyTarget, result artifactdelete.CopyResult) error {
			write := rawExecutionTx(pool, runner, func(store *postgres.Store, ctx context.Context, lease artifactdelete.Lease) (struct{}, error) {
				return struct{}{}, store.FinishCopy(ctx, lease, target, result)
			})
			_, err := write(ctx, lease)
			return err
		},
		Defer: func(ctx context.Context, lease artifactdelete.Lease, delay time.Duration) (artifactdelete.DeferResult, error) {
			write := rawExecutionTx(pool, runner, func(store *postgres.Store, ctx context.Context, lease artifactdelete.Lease) (artifactdelete.DeferResult, error) {
				return store.DeferExecution(ctx, lease, delay)
			})
			return write(ctx, lease)
		},
	}, nil
}

func rawExecutionTx[I, O any](
	pool *pgxpool.Pool,
	runner *database.Runner,
	step func(*postgres.Store, context.Context, I) (O, error),
) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (O, error) {
		var result O
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var err error
			result, err = step(postgres.New(pool, scope), ctx, input)
			return err
		})
		if err != nil {
			var zero O
			if errors.Is(err, database.ErrCommitUnknown) {
				return zero, errors.Join(artifactdelete.ErrLeaseOutcomeUnknown, database.ErrCommitUnknown)
			}
			return zero, err
		}

		return result, nil
	}
}

// PrepareRawArtifactNormalization connects one bounded Compute step. The caller
// owns scheduling and closes the client when it stops using the capability.
func PrepareRawArtifactNormalization(
	pool *pgxpool.Pool, runner *database.Runner, options NormalizationOptions,
) (artifactdelete.ProcessNormalization, func(), error) {
	execution, err := NewRawArtifactExecution(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	client, err := compute.New(options)
	if err != nil {
		return nil, nil, artifactdelete.ErrNormalizationConfig
	}

	return application.NewRawNormalizationStep(execution, client.PurgeRawArtifactRun), client.Close, nil
}

// PrepareRawArtifactCopies connects the captured Raw-only copies to the same
// fenced file adapters that Book deletion uses. The caller owns scheduling and
// calls the returned function when it stops using the capability.
func PrepareRawArtifactCopies(
	pool *pgxpool.Pool, runner *database.Runner, runRoot, coreRoot, goRoot, storageID string,
) (artifactdelete.ProcessCopies, func(), error) {
	execution, err := NewRawArtifactExecution(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	run, closeRun, err := PrepareRunCopyPurge(runRoot)
	if err != nil {
		return nil, nil, artifactdelete.ErrCopyStorageUnavailable
	}
	artifact, closeArtifact, err := PrepareArtifactCopyPurge(coreRoot, goRoot, storageID)
	if err != nil {
		closeRun()
		return nil, nil, artifactdelete.ErrCopyStorageUnavailable
	}

	purge := func(ctx context.Context, target artifactdelete.CopyTarget) (artifactdelete.CopyResult, error) {
		switch target.Kind {
		case artifactdelete.CopyRun:
			result, err := run(ctx, target.RunID)
			return rawCopyResult(result), err
		case artifactdelete.CopyRawSlot, artifactdelete.CopyArtifact:
			kind := bookdelete.RawSlotCopy
			if target.Kind == artifactdelete.CopyArtifact {
				kind = bookdelete.LegacyArtifactCopy
			}
			result, err := artifact(ctx, bookdelete.ArtifactCopyTarget{
				Kind: kind, ArtifactID: target.ArtifactID, SessionID: target.SessionID,
				Role: target.Role, ObjectKey: target.ObjectKey,
			})
			return rawCopyResult(result), err
		default:
			return artifactdelete.CopyPending, artifactdelete.ErrIntegrity
		}
	}

	return application.NewRawCopyStep(execution, purge), func() { closeArtifact(); closeRun() }, nil
}

// Only a verified absence is recorded. Anything else keeps the request retryable.
func rawCopyResult(result bookdelete.CopyResult) artifactdelete.CopyResult {
	if result == bookdelete.CopyAbsent {
		return artifactdelete.CopyAbsent
	}
	return artifactdelete.CopyPending
}

// PrepareRawArtifactObjects connects the adopted original to the same fenced
// Core and Go file purge that Book deletion uses. The caller owns scheduling
// and calls the returned function when it stops using the capability.
func PrepareRawArtifactObjects(
	pool *pgxpool.Pool, runner *database.Runner, coreRoot, goRoot, storageID string,
) (artifactdelete.ProcessRawObjects, func(), error) {
	execution, err := NewRawArtifactExecution(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	original, closeFiles, err := PrepareRawObjectPurge(coreRoot, goRoot, storageID)
	if err != nil {
		return nil, nil, artifactdelete.ErrRawObjectStorageUnavailable
	}

	purge := func(ctx context.Context, target artifactdelete.RawObjectTarget) (artifactdelete.CopyResult, error) {
		result, err := original(ctx, bookdelete.RawObjectTarget{
			ArtifactID: target.ArtifactID, SessionID: target.SessionID, Role: target.Role, ObjectKey: target.ObjectKey,
		})
		return rawCopyResult(result), err
	}

	return application.NewRawObjectStep(execution, purge), closeFiles, nil
}
