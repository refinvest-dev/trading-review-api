package composition

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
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
	return NewOwnerHTTP(accountCreateAdmissionOptions(pool, runner, options, nextID))
}

func accountCreateAdmissionOptions(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options OwnerAdmissionOptions,
	nextID func(context.Context) (int64, error),
) OwnerAdmissionOptions {
	now := options.Now
	options.CreateAccount = func(ctx context.Context, input accountcreate.Command, revision int64) (accountcreate.Result, error) {
		authorize := bindOwnerRevision(input.OwnerID, revision)
		create, err := account.NewCreator(pool, runner, account.CreationOptions{
			NextID: nextID, Now: now, AuthorizeOwner: authorize,
		})
		if err != nil {
			return accountcreate.Result{}, err
		}
		return create(ctx, input)
	}

	return options
}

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
		options.Callers[i].CreateImportAllowed = false
	}

	return NewOwnerHTTP(bookCreateAdmissionOptions(pool, runner, options, nextID))
}

func bookCreateAdmissionOptions(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options OwnerAdmissionOptions,
	nextID func(context.Context) (int64, error),
) OwnerAdmissionOptions {
	now := options.Now
	options.CreateBook = func(ctx context.Context, input bookcreate.Command, revision int64) (bookcreate.Result, error) {
		create, err := book.NewCreator(pool, runner, book.CreationOptions{
			NextID: nextID, Now: now, AuthorizeOwner: bindOwnerRevision(input.OwnerID, revision),
		})
		if err != nil {
			return bookcreate.Result{}, err
		}
		return create(ctx, input)
	}

	return options
}

// bindOwnerRevision supplies the already verified receipt to the command for its transaction check.
func bindOwnerRevision(member string, revision int64) func(context.Context, string) (int64, error) {
	return func(ctx context.Context, owner string) (int64, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if owner != member {
			return 0, owneradmission.ErrMemberDenied
		}
		return revision, nil
	}
}
