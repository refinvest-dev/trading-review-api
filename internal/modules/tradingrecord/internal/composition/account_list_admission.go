package composition

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewAccountListAdmission(pool *pgxpool.Pool, runner *database.Runner, options OwnerAdmissionOptions) (owneradmission.AccountLister, func(), error) {
	options.Account, options.Book = nil, nil
	prepared, err := accountListAdmissionOptions(pool, runner, options)
	if err != nil {
		return nil, nil, err
	}

	gate, close, err := prepareOwnerAdmission(prepared)
	if err != nil {
		return nil, nil, err
	}

	return gate, close, nil
}

func NewAccountListHTTP(pool *pgxpool.Pool, runner *database.Runner, options OwnerAdmissionOptions) (http.Handler, func(), error) {
	options.Account, options.Book = nil, nil
	prepared, err := accountListAdmissionOptions(pool, runner, options)
	if err != nil {
		return nil, nil, err
	}

	return NewOwnerHTTP(prepared)
}

func accountListAdmissionOptions(pool *pgxpool.Pool, runner *database.Runner, options OwnerAdmissionOptions) (OwnerAdmissionOptions, error) {
	if pool == nil || runner == nil {
		return OwnerAdmissionOptions{}, owneradmission.ErrConfig
	}

	// Gate alone calls this private consumer, after validating the list token/current authority.
	// The authorization closure is request-local and bound to that verified owner, never default allow.
	options.ListAccounts = func(ctx context.Context, request ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
		member := request.OwnerID
		authorize := func(ctx context.Context, owner string) error {
			if err := ctx.Err(); err != nil {
				return err
			}

			if owner != member {
				return owneradmission.ErrMemberDenied
			}

			return nil
		}

		list, err := ownerread.NewAccountLister(pool, runner, authorize)
		if err != nil {
			return ownerquery.AccountPage{}, err
		}

		return list(ctx, request)
	}

	return options, nil
}
