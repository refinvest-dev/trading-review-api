// Package composition connects module implementations; business code consumes ports and contracts.
package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	reader "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	accountapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/account"
	bookapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type ownerQueries struct {
	account *accountapp.Getter
	book    *bookapp.Getter
}

// BindOwnerQueries creates capabilities for this transaction scope only.
func BindOwnerQueries(pool *pgxpool.Pool, scope *database.Scope) ownerquery.Queries {
	var read persistence.OwnerReader = reader.New(pool, scope)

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
