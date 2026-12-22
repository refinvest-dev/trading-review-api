package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

type AccountSnapshot struct {
	Found, Deleted bool
	Scope          account.Scope
	View           ownerquery.Account
}

type BookSnapshot struct {
	Found         bool
	ParentFound   bool
	Deleted       bool
	ParentDeleted bool
	Scope         book.Scope
	Parent        account.Scope
	View          ownerquery.Book
}

// OwnerReader returns each owner/parent/tombstone snapshot from a single DB statement.
type OwnerReader interface {
	Account(context.Context, ident.OwnerID, ident.AccountID) (AccountSnapshot, error)
	Book(context.Context, ident.OwnerID, ident.BookID) (BookSnapshot, error)
}
