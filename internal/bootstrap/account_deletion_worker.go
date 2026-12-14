package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewAccountDeletionWorker prepares in-process execution. The pool and Runner
// are borrowed and the caller owns scheduling.
func NewAccountDeletionWorker(pool *pgxpool.Pool, runner *database.Runner) (*deletion.AccountWorker, error) {
	if pool == nil || runner == nil {
		return nil, accountdelete.ErrUnavailable
	}

	record, err := tradingrecord.New(pool)
	if err != nil {
		return nil, accountdelete.ErrUnavailable
	}
	analyses, err := analysis.New(pool)
	if err != nil {
		return nil, accountdelete.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, accountdelete.Execution) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, record.BindAccountDeletionExecution(scope))
		})
		return accountWorkerCommitError(err)
	}
	withParticipantsTx := func(ctx context.Context, fn func(context.Context, deletion.AccountDeletionParticipants) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			execution := record.BindAccountDeletionExecution(scope)
			return fn(ctx, deletion.AccountDeletionParticipants{
				Dependency:                 record.BindAccountBookDependencyVerification(scope),
				VerifyRecord:               record.BindCompletedBookVerification(scope),
				VerifyAnalysis:             analyses.BindCompletedBookVerification(scope),
				VerifyEmptyAccountAnalysis: analyses.BindEmptyAccountDeletion(scope),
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
