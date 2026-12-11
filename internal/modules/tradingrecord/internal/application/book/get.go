package book

import (
	"context"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/internal/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type Getter struct {
	read func(context.Context, account.OwnerID, book.ID) (persistence.BookSnapshot, error)
}

func NewGetter(read func(context.Context, account.OwnerID, book.ID) (persistence.BookSnapshot, error)) *Getter {
	return &Getter{read: read}
}

func (g *Getter) Get(ctx context.Context, request query.Request) (query.Book, error) {
	owner, id, err := ownerread.ParseIDs(request)
	if err != nil {
		return query.Book{}, err
	}

	if g == nil || g.read == nil {
		return query.Book{}, query.ErrUnavailable
	}

	snapshot, err := g.read(ctx, owner, book.ID(id))
	if err != nil {
		return query.Book{}, err
	}

	if snapshot.Deleted {
		return query.Book{}, query.ErrDeleted
	}
	if !snapshot.Found {
		return query.Book{}, query.ErrNotFound
	}
	if snapshot.Scope.ID != book.ID(id) || snapshot.Scope.Owner != owner {
		return query.Book{}, query.ErrNotFound
	}
	if snapshot.ParentDeleted {
		return query.Book{}, query.ErrDeleted
	}
	if !snapshot.ParentFound {
		return query.Book{}, query.ErrUnavailable
	}

	if err = ownerread.AccessError(snapshot.Scope.RequireRead(owner, snapshot.Parent)); err != nil {
		return query.Book{}, err
	}

	return snapshot.View, nil
}
