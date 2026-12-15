package composition

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewRawArtifactDeletionExecution(pool *pgxpool.Pool, runner *database.Runner) (artifactdelete.Execution, error) {
	if pool == nil || runner == nil {
		return artifactdelete.Execution{}, artifactdelete.ErrUnavailable
	}

	return artifactdelete.Execution{
		Claim:             rawExecutionTx(pool, runner, (*artifactdeletion.Store).ClaimExecution),
		BeginCancellation: rawExecutionTx(pool, runner, (*artifactdeletion.Store).BeginCancellation),
		PlanNormalization: rawExecutionTx(pool, runner, (*artifactdeletion.Store).PlanNormalization),
		FinishNormalization: func(ctx context.Context, lease artifactdelete.Lease, receipt artifactdelete.NormalizationReceipt) error {
			write := rawExecutionTx(pool, runner, func(store *artifactdeletion.Store, ctx context.Context, lease artifactdelete.Lease) (struct{}, error) {
				return struct{}{}, store.FinishNormalization(ctx, lease, receipt)
			})
			_, err := write(ctx, lease)
			return err
		},
		VerifyComputeRuntime: rawExecutionTx(pool, runner, (*artifactdeletion.Store).VerifyComputeRuntime),
		BeginPrimaryPurge:    rawExecutionTx(pool, runner, (*artifactdeletion.Store).BeginPrimaryPurge),
		BeginObjectPurge:     rawExecutionTx(pool, runner, (*artifactdeletion.Store).BeginObjectPurge),
		PlanRawObject:        rawExecutionTx(pool, runner, (*artifactdeletion.Store).PlanRawObject),
		VerifyRawObjects:     rawExecutionTx(pool, runner, (*artifactdeletion.Store).VerifyRawObjects),
		FinishRawObject: func(ctx context.Context, lease artifactdelete.Lease, target artifactdelete.RawObjectTarget, result artifactdelete.CopyResult) error {
			write := rawExecutionTx(pool, runner, func(store *artifactdeletion.Store, ctx context.Context, lease artifactdelete.Lease) (struct{}, error) {
				return struct{}{}, store.FinishRawObject(ctx, lease, target, result)
			})
			_, err := write(ctx, lease)
			return err
		},
		VerifyRawKeys:         rawExecutionTx(pool, runner, (*artifactdeletion.Store).VerifyRawKeys),
		Complete:              rawExecutionTx(pool, runner, (*artifactdeletion.Store).Complete),
		PlanCopy:              rawExecutionTx(pool, runner, (*artifactdeletion.Store).PlanCopy),
		VerifyTemporaryCopies: rawExecutionTx(pool, runner, (*artifactdeletion.Store).VerifyTemporaryCopies),
		FinishCopy: func(ctx context.Context, lease artifactdelete.Lease, target artifactdelete.CopyTarget, result artifactdelete.CopyResult) error {
			write := rawExecutionTx(pool, runner, func(store *artifactdeletion.Store, ctx context.Context, lease artifactdelete.Lease) (struct{}, error) {
				return struct{}{}, store.FinishCopy(ctx, lease, target, result)
			})
			_, err := write(ctx, lease)
			return err
		},
		Defer: func(ctx context.Context, lease artifactdelete.Lease, delay time.Duration) (artifactdelete.DeferResult, error) {
			write := rawExecutionTx(pool, runner, func(store *artifactdeletion.Store, ctx context.Context, lease artifactdelete.Lease) (artifactdelete.DeferResult, error) {
				return store.DeferExecution(ctx, lease, delay)
			})
			return write(ctx, lease)
		},
	}, nil
}

func rawExecutionTx[I, O any](
	pool *pgxpool.Pool,
	runner *database.Runner,
	step func(*artifactdeletion.Store, context.Context, I) (O, error),
) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (O, error) {
		var result O
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var err error
			result, err = step(artifactdeletion.New(pool, scope), ctx, input)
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
