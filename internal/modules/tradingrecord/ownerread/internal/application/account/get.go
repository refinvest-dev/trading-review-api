package account

import (
	"context"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/internal/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

type Getter struct {
	read func(context.Context, ident.OwnerID, ident.AccountID) (port.AccountSnapshot, error)
}

func NewGetter(read func(context.Context, ident.OwnerID, ident.AccountID) (port.AccountSnapshot, error)) *Getter {
	return &Getter{read: read}
}

func (g *Getter) Get(ctx context.Context, request query.Request) (query.Account, error) {
	owner, id, err := ownerread.ParseIDs(request)
	if err != nil {
		return query.Account{}, err
	}

	if g == nil || g.read == nil {
		return query.Account{}, query.ErrUnavailable
	}

	snapshot, err := g.read(ctx, owner, ident.AccountID(id))
	if err != nil {
		return query.Account{}, err
	}

	if snapshot.Deleted {
		return query.Account{}, query.ErrDeleted
	}
	if !snapshot.Found {
		return query.Account{}, query.ErrNotFound
	}
	if snapshot.Scope.ID != ident.AccountID(id) {
		return query.Account{}, query.ErrUnavailable
	}

	if err = ownerread.AccessError(snapshot.Scope.RequireRead(owner)); err != nil {
		return query.Account{}, err
	}

	return snapshot.View, nil
}
