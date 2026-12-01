package composition

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportAdmission connects the command to an already verified Member revision.
func NewImportAdmission(
	pool *pgxpool.Pool,
	runner *database.Runner,
	nextID func(context.Context) (int64, error),
	now func() time.Time,
	resolvePins func(context.Context, *string) (command.PinProfile, error),
	probeTimeout time.Duration,
) (command.Admit, error) {
	if pool == nil || runner == nil || nextID == nil || now == nil || resolvePins == nil || probeTimeout <= 0 {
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
		create, err := newImportCreator(pool, runner, nextID, now, nil, resolvePins, probeTimeout, lock)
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
		return readImportView(ctx, pool, runner, lock, member, book, session, now())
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
		return importsession.SessionView{}, importPreparationError(err)
	}
	return view, nil
}
