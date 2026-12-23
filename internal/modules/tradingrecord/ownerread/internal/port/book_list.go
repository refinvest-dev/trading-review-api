package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/domain"
)

type BookListItem struct {
	Scope domain.BookScope
	View  ownerquery.Book
}

type BookListSnapshot struct {
	ParentFound   bool
	ParentDeleted bool
	Parent        accountstate.Scope
	Items         []BookListItem
	Total         int64
}

// BookListReader includes the parent Guard and page/count in one statement snapshot.
type BookListReader interface {
	ListBooks(context.Context, ident.OwnerID, ident.AccountID, int64, int32) (BookListSnapshot, error)
}

type BookListTx func(context.Context, func(context.Context, BookListReader) error) error
