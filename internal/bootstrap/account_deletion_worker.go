package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	analysisdeletion "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewAccountDeletionWorker prepares in-process execution. The pool and Runner
// are borrowed and the caller owns scheduling.
func NewAccountDeletionWorker(pool *pgxpool.Pool, runner *database.Runner) (*deletion.AccountWorker, error) {
	if pool == nil || runner == nil {
		return nil, accountdelete.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, accountdelete.Execution) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, recorddeletion.BindAccountExecution(pool, scope, analysisdeletion.BindAccountRuns(pool, scope)))
		})
		return accountWorkerCommitError(err)
	}
	withParticipantsTx := func(ctx context.Context, fn func(context.Context, deletion.AccountDeletionParticipants) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			execution := recorddeletion.BindAccountExecution(pool, scope, analysisdeletion.BindAccountRuns(pool, scope))
			return fn(ctx, deletion.AccountDeletionParticipants{
				Dependency:                 recorddeletion.BindAccountBookDependencyVerification(pool, scope),
				VerifyRecord:               recorddeletion.BindCompletedBookVerification(pool, scope),
				VerifyAnalysis:             analysisdeletion.BindCompletedBookVerification(pool, scope),
				VerifyEmptyAccountAnalysis: analysisdeletion.BindEmptyAccount(pool, scope),
				PurgePrimary:               execution.PurgePrimary,
				PurgeInternalBookPrimary:   execution.PurgeInternalBookPrimary,
				VerifyInternalRawStorage:   execution.VerifyInternalRawStorage,
				VerifyInternalDerived:      execution.VerifyInternalDerived,
				BeginObjectPurge:           execution.BeginObjectPurge,
				Complete:                   execution.Complete,
			})
		})
		return accountWorkerCommitError(err)
	}

	return deletion.NewAccountWorker(withTx, withParticipantsTx), nil
}

func accountWorkerCommitError(err error) error {
	if errors.Is(err, database.ErrCommitUnknown) {
		return errors.Join(accountdelete.ErrLeaseOutcomeUnknown, err)
	}
	return err
}
