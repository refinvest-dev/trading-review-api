package importing

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type AdmissionOptions struct {
	NextID             func(context.Context) (int64, error)
	ReplayProbeTimeout time.Duration
	Now                func() time.Time
	ResolvePins        func(context.Context, *string) (command.PinProfile, error)
}

// NewAdmission prepares ADR-091 admission and its post-commit response read.
// The caller must supply the verified Import creation Member and policy revision.
func NewAdmission(pool *pgxpool.Pool, runner *database.Runner, options AdmissionOptions) (command.Admit, error) {
	if pool == nil || runner == nil || options.NextID == nil || options.Now == nil ||
		options.ResolvePins == nil || options.ReplayProbeTimeout <= 0 {
		return nil, command.ErrUnavailable
	}

	return func(ctx context.Context, input command.Command, revision int64) (importsession.SessionView, error) {
		member, err := strconv.ParseInt(input.OwnerID, 10, 64)
		if err != nil || member <= 0 || input.OwnerID != strconv.FormatInt(member, 10) || revision <= 0 {
			return importsession.SessionView{}, command.ErrAuthorityUnavailable
		}

		lock := func(ctx context.Context, scope *database.Scope) error {
			return store.LockMember(ctx, pool, scope, member, revision)
		}
		create, err := newCreator(
			pool, runner, options.NextID, options.Now, nil, options.ResolvePins, options.ReplayProbeTimeout, lock,
		)
		if err != nil {
			return importsession.SessionView{}, err
		}
		receipt, err := create(ctx, input)
		if err != nil {
			return importsession.SessionView{}, err
		}

		book, err := strconv.ParseInt(input.BookID, 10, 64)
		if err != nil || book <= 0 {
			return importsession.SessionView{}, command.ErrIntegrity
		}
		session, err := strconv.ParseInt(receipt.SessionID, 10, 64)
		if err != nil || session <= 0 {
			return importsession.SessionView{}, command.ErrIntegrity
		}
		return readImportView(ctx, pool, runner, lock, member, book, session, options.Now())
	}, nil
}

func readImportView(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner,
	lock func(context.Context, *database.Scope) error, member, book, session int64, now time.Time,
) (importsession.SessionView, error) {
	var view importsession.SessionView
	err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		if err := lock(ctx, scope); err != nil {
			return err
		}
		var err error
		view, err = store.NewSessionReader(pool, scope).GetForBook(ctx, member, book, session, now)
		return err
	})
	if err != nil {
		// This transaction has no business writes. Its failure does not change the admission commit.
		return importsession.SessionView{}, preparationError(err)
	}
	return view, nil
}
