package composition

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewAccountCreateHTTP(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options OwnerAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.Account, options.Book, options.ListAccounts, options.ListBooks = nil, nil, nil, nil
	for i := range options.Callers {
		options.Callers[i].ReadAllowed = false
		options.Callers[i].ListAccountsAllowed = false
		options.Callers[i].ListBooksAllowed = false
	}
	now := options.Now
	options.CreateAccount = func(ctx context.Context, input command.Command, revision int64) (command.Result, error) {
		member := input.OwnerID
		// Gate already checked Core authority with the request context. Bind
		// that receipt to this command; AccountCreationStore rechecks its revision.
		authorize := func(ctx context.Context, owner string) (int64, error) {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			if owner != member {
				return 0, owneradmission.ErrMemberDenied
			}
			return revision, nil
		}
		create, err := NewAccountCreator(pool, runner, nextID, now, authorize)
		if err != nil {
			return command.Result{}, err
		}
		return create(ctx, input)
	}

	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	return accountcreate.New(gate.CreateAccountInput, options.RequestTimeout), close, nil
}
