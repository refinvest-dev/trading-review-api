// Package ownerread assembles the owner-scoped Account and Book reads. Callers
// supply the verified owner; it installs no route or authentication profile.
package ownerread

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/postgres"
	accountapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/account"
	bookapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type ownerQueries struct {
	account *accountapp.Getter
	book    *bookapp.Getter
}

// Bind creates capabilities for this transaction scope only. A nil, expired or
// foreign scope fails when used; there is no pool fallback.
func Bind(pool *pgxpool.Pool, scope *database.Scope) ownerquery.Queries {
	var read port.OwnerReader = postgres.New(pool, scope)

	return ownerQueries{
		account: accountapp.NewGetter(read.Account),
		book:    bookapp.NewGetter(read.Book),
	}
}

func (q ownerQueries) Account(ctx context.Context, request ownerquery.Request) (ownerquery.Account, error) {
	return q.account.Get(ctx, request)
}

func (q ownerQueries) Book(ctx context.Context, request ownerquery.Request) (ownerquery.Book, error) {
	return q.book.Get(ctx, request)
}
