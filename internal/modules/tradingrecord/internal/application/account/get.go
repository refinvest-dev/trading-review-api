package account

import (
	"context"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/internal/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type Getter struct {
	read func(context.Context, account.OwnerID, account.ID) (persistence.AccountSnapshot, error)
}

func NewGetter(read func(context.Context, account.OwnerID, account.ID) (persistence.AccountSnapshot, error)) *Getter {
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

	snapshot, err := g.read(ctx, owner, account.ID(id))
	if err != nil {
		return query.Account{}, err
	}

	if snapshot.Deleted {
		return query.Account{}, query.ErrDeleted
	}
	if !snapshot.Found {
		return query.Account{}, query.ErrNotFound
	}
	if snapshot.Scope.ID != account.ID(id) {
		return query.Account{}, query.ErrUnavailable
	}

	if err = ownerread.AccessError(snapshot.Scope.RequireRead(owner)); err != nil {
		return query.Account{}, err
	}

	return snapshot.View, nil
}
