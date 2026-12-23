package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/domain"
)

type AccountSnapshot struct {
	Found, Deleted bool
	Scope          accountstate.Scope
	View           ownerquery.Account
}

type BookSnapshot struct {
	Found         bool
	ParentFound   bool
	Deleted       bool
	ParentDeleted bool
	Scope         domain.BookScope
	Parent        accountstate.Scope
	View          ownerquery.Book
}

// OwnerReader returns each owner/parent/tombstone snapshot from a single DB statement.
type OwnerReader interface {
	Account(context.Context, ident.OwnerID, ident.AccountID) (AccountSnapshot, error)
	Book(context.Context, ident.OwnerID, ident.BookID) (BookSnapshot, error)
}
