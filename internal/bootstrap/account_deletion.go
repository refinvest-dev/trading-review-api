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

// NewAccountDeletionAdmission composes the in-process capability. LockMember
// must enforce the Account DELETE authority revision in the supplied Tx.
func NewAccountDeletionAdmission(
	pool *pgxpool.Pool,
	runner *database.Runner,
	lockMember func(context.Context, *database.Scope, int64, int64) error,
) (accountdelete.Execute, error) {
	withTx, err := accountDeletionTransaction(pool, runner, lockMember)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, cmd accountdelete.Command, revision, requestID int64) (accountdelete.Receipt, error) {
		return deletion.AdmitAccount(ctx, withTx, cmd, revision, requestID)
	}, nil
}

func accountDeletionTransaction(
	pool *pgxpool.Pool, runner *database.Runner,
	lockMember func(context.Context, *database.Scope, int64, int64) error,
) (deletion.RunAccountAdmission, error) {
	if pool == nil || runner == nil || lockMember == nil {
		return nil, accountdelete.ErrUnavailable
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, accountdelete.ErrUnavailable
	}
	analyses, err := analysis.New(pool)
	if err != nil {
		return nil, accountdelete.ErrUnavailable
	}

	return func(ctx context.Context, fn func(context.Context, deletion.AccountParticipants) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, deletion.AccountParticipants{
				LockMemberAuthority: func(ctx context.Context, owner, revision int64) error {
					return lockMember(ctx, scope, owner, revision)
				},
				Record:              records.BindAccountDeletion(scope),
				CaptureReprocessing: records.BindReprocessingAccountInventory(scope),
				CaptureAnalysis:     analyses.BindAccountInventory(scope),
			})
		})
		if errors.Is(err, database.ErrCommitUnknown) {
			return errors.Join(accountdelete.ErrOutcomeUnknown, err)
		}
		return err
	}, nil
}
