package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewBookDeletionAdmission binds the in-process deletion participants to one transaction.
func NewBookDeletionAdmission(pool *pgxpool.Pool, runner *database.Runner) (deletion.AdmitBookFunc, error) {
	run, err := bookDeletionTransaction(pool, runner)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, cmd bookdelete.Command, revision, newID int64) (bookdelete.Receipt, error) {
		return deletion.AdmitBook(ctx, run, cmd, revision, newID)
	}, nil
}

// NewBookDeletionIngress composes the authenticated in-process deletion capability.
// The caller owns the authority connection lifecycle. The pool and Runner are borrowed.
func NewBookDeletionIngress(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options tradingrecord.OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (owneradmission.DeleteBook, func(), error) {
	execute, err := newBookDeletionExecute(pool, runner, nextID)
	if err != nil {
		return nil, nil, err
	}
	return tradingrecord.NewBookDeletionAuthority(options, execute)
}

func newBookDeletionExecute(pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error)) (bookdelete.Execute, error) {
	run, err := bookDeletionTransaction(pool, runner)
	if err != nil || nextID == nil {
		return nil, owneradmission.ErrConfig
	}
	withTx := func(ctx context.Context, fn func(context.Context, deletion.BookParticipants) error) error {
		return bookDeletionError(run(ctx, fn))
	}
	return func(ctx context.Context, cmd bookdelete.Command, revision int64) (bookdelete.Receipt, error) {
		return deletion.AdmitAuthorizedBook(ctx, withTx, nextID, cmd, revision)
	}, nil
}

func bookDeletionTransaction(pool *pgxpool.Pool, runner *database.Runner) (deletion.RunBookAdmission, error) {
	if pool == nil || runner == nil {
		return nil, bookdelete.ErrUnavailable
	}

	analyses, err := analysis.New(pool)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, admit func(context.Context, deletion.BookParticipants) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return admit(ctx, deletion.BookParticipants{
				Record:              recorddeletion.BindBook(pool, scope),
				CaptureReprocessing: recorddeletion.BindReprocessingBookInventory(pool, scope),
				CaptureAnalysis:     analyses.BindBookInventory(scope),
			})
		})
	}, nil
}

func bookDeletionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, database.ErrCommitUnknown) {
		return bookdelete.ErrOutcomeUnknown
	}
	for _, kind := range []error{
		context.Canceled, context.DeadlineExceeded,
		bookdelete.ErrInvalidArgument, bookdelete.ErrInvalidKey,
		bookdelete.ErrNotFound, bookdelete.ErrDeleted, bookdelete.ErrConflict,
		bookdelete.ErrIntegrity, bookdelete.ErrUnavailable,
		bookdelete.ErrAuthorityDenied, bookdelete.ErrAuthorityUnavailable,
	} {
		if errors.Is(err, kind) {
			return kind
		}
	}

	return bookdelete.ErrUnavailable
}
