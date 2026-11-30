package composition

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	createhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewBookCreateHTTP(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options OwnerAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.Account, options.Book, options.ListAccounts, options.ListBooks, options.CreateAccount = nil, nil, nil, nil, nil
	for i := range options.Callers {
		options.Callers[i].ReadAllowed = false
		options.Callers[i].ListAccountsAllowed = false
		options.Callers[i].ListBooksAllowed = false
		options.Callers[i].CreateAccountAllowed = false
	}

	now := options.Now
	options.CreateBook = func(ctx context.Context, input command.Command, revision int64) (command.Result, error) {
		create, err := NewBookCreator(pool, runner, nextID, now, bindOwnerRevision(input.OwnerID, revision))
		if err != nil {
			return command.Result{}, err
		}
		return create(ctx, input)
	}

	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	return createhttp.New(gate.CreateBookInput, options.RequestTimeout), close, nil
}
