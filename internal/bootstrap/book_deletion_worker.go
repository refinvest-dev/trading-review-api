package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewBookDeletionWorker prepares in-process execution using a borrowed pool and Runner.
func NewBookDeletionWorker(pool *pgxpool.Pool, runner *database.Runner) (*deletion.BookWorker, error) {
	return newScopedDeletionWorker(pool, runner,
		(*tradingrecord.Module).BindBookDeletionExecution, (*analysis.Module).BindEmptyBookDeletion)
}

// NewSessionDeletionWorker prepares execution of admitted ImportSession
// deletions. It runs the Book steps over one Session of a Book that stays.
func NewSessionDeletionWorker(pool *pgxpool.Pool, runner *database.Runner) (*deletion.BookWorker, error) {
	return newScopedDeletionWorker(pool, runner,
		(*tradingrecord.Module).BindSessionDeletionExecution, (*analysis.Module).BindEmptySessionDeletion)
}

func newScopedDeletionWorker(
	pool *pgxpool.Pool,
	runner *database.Runner,
	bindRecord func(*tradingrecord.Module, *database.Scope) bookdelete.Execution,
	bindAnalysis func(*analysis.Module, *database.Scope) func(context.Context, bookdelete.Lease) error,
) (*deletion.BookWorker, error) {
	if pool == nil || runner == nil {
		return nil, bookdelete.ErrUnavailable
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, err
	}

	analyses, err := analysis.New(pool)
	if err != nil {
		return nil, err
	}

	withTx := func(ctx context.Context, execute func(context.Context, bookdelete.Execution) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return execute(ctx, bindRecord(records, scope))
		})
		return bookExecutionError(err)
	}
	withCompletionTx := func(ctx context.Context, complete func(context.Context, deletion.BookCompletionParticipants) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return complete(ctx, deletion.BookCompletionParticipants{
				CompleteRecord:      bindRecord(records, scope).Complete,
				VerifyAnalysisEmpty: bindAnalysis(analyses, scope),
			})
		})
		return bookExecutionError(err)
	}

	return deletion.NewBookWorker(withTx, withCompletionTx), nil
}

func bookExecutionError(err error) error {
	switch {
	case errors.Is(err, database.ErrCommitUnknown):
		return bookdelete.ErrLeaseOutcomeUnknown
	case errors.Is(err, bookdelete.ErrLeaseLost):
		return bookdelete.ErrLeaseLost
	case errors.Is(err, bookdelete.ErrExecutionControl):
		return bookdelete.ErrExecutionControl
	case errors.Is(err, bookdelete.ErrExecutionDeadline):
		return bookdelete.ErrExecutionDeadline
	default:
		return bookDeletionError(err)
	}
}

// PrepareBookNormalizationWorker prepares one-item execution and a close
// function for the Compute client. The caller owns process scheduling.
func PrepareBookNormalizationWorker(
	pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.NormalizationDeletionOptions,
) (func(context.Context, bookdelete.Lease) (bookdelete.NormalizationResult, error), func(), error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	purge, closeClient, err := tradingrecord.PrepareNormalizationDeletion(options)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, lease bookdelete.Lease) (bookdelete.NormalizationResult, error) {
		return worker.ProcessNormalization(ctx, lease, purge)
	}, closeClient, nil
}

// PrepareBookRunCopyWorker prepares the local workspace capability. The caller
// supplies the existing Core workspace root and owns scheduling and cleanup.
func PrepareBookRunCopyWorker(
	pool *pgxpool.Pool, runner *database.Runner, root string,
) (func(context.Context, bookdelete.Lease) (bookdelete.CopyResult, error), func(), error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	purge, closeWorkspace, err := tradingrecord.PrepareRunCopyPurge(root)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, lease bookdelete.Lease) (bookdelete.CopyResult, error) {
		return worker.ProcessRunCopy(ctx, lease, purge)
	}, closeWorkspace, nil
}

// PrepareBookSessionCopyWorker assumes the Core upload writers are drained and
// that the prepared roots cover the carried-over files. The caller owns scheduling.
func PrepareBookSessionCopyWorker(
	pool *pgxpool.Pool, runner *database.Runner, coreRoot, goRoot, storageID string,
) (func(context.Context, bookdelete.Lease) (bookdelete.CopyResult, error), func(), error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	purge, closeFiles, err := tradingrecord.PrepareSessionCopyPurge(coreRoot, goRoot, storageID)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, lease bookdelete.Lease) (bookdelete.CopyResult, error) {
		return worker.ProcessSessionCopy(ctx, lease, purge)
	}, closeFiles, nil
}

// PrepareBookArtifactCopyWorker prepares the copy checks after upload workers
// and storage mounts have been handed over. The caller owns scheduling.
func PrepareBookArtifactCopyWorker(
	pool *pgxpool.Pool, runner *database.Runner, coreRoot, goRoot, storageID string,
) (func(context.Context, bookdelete.Lease) (bookdelete.CopyResult, error), func(), error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	purge, closeFiles, err := tradingrecord.PrepareArtifactCopyPurge(coreRoot, goRoot, storageID)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, lease bookdelete.Lease) (bookdelete.CopyResult, error) {
		return worker.ProcessArtifactCopy(ctx, lease, purge)
	}, closeFiles, nil
}

// PrepareBookLegacyCopyWorker uses the handed-over Core artifact and spool
// roots. The caller owns writer drain, root inventory and scheduling.
func PrepareBookLegacyCopyWorker(
	pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.LegacyCopyOptions,
) (func(context.Context, bookdelete.Lease) (bookdelete.CopyResult, error), func(), error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	purge, closeFiles, err := tradingrecord.PrepareLegacyCopyPurge(options)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, lease bookdelete.Lease) (bookdelete.CopyResult, error) {
		return worker.ProcessLegacyCopy(ctx, lease, purge)
	}, closeFiles, nil
}

// PrepareBookRawObjectWorker uses handed-over Core and Go storage roots. The
// caller owns writer drain, the root inventory and scheduling.
func PrepareBookRawObjectWorker(
	pool *pgxpool.Pool, runner *database.Runner, coreRoot, goRoot, storageID string,
) (func(context.Context, bookdelete.Lease) (bookdelete.CopyResult, error), func(), error) {
	worker, err := NewBookDeletionWorker(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	purge, closeFiles, err := tradingrecord.PrepareRawObjectPurge(coreRoot, goRoot, storageID)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, lease bookdelete.Lease) (bookdelete.CopyResult, error) {
		return worker.ProcessRawObject(ctx, lease, purge)
	}, closeFiles, nil
}
