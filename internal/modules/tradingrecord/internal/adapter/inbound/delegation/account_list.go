package delegation

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) ListAccounts(ctx context.Context, request owneradmission.Request, input owneradmission.AccountListQuery) (ownerquery.AccountPage, error) {
	return g.ListAccountsInput(ctx, request, func() (owneradmission.AccountListQuery, error) { return input, nil })
}

func (g *Gate) ListAccountsInput(ctx context.Context, request owneradmission.Request, decode func() (owneradmission.AccountListQuery, error)) (ownerquery.AccountPage, error) {
	var result ownerquery.AccountPage
	err := g.run(ctx, request, authority.AccountListProfile, func(ctx context.Context, member string) error {
		if decode == nil || g.listAccounts == nil {
			return ownerquery.ErrUnavailable
		}

		input, err := decode()
		if err != nil {
			return err
		}
		if input.Page < 0 || input.Page > math.MaxInt32 || input.Size < 1 || input.Size > 100 {
			return ownerquery.ErrInvalidArgument
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		result, err = g.listAccounts(ctx, ownerquery.ListAccountsQuery{OwnerID: member, Page: input.Page, Size: input.Size})
		return err
	})
	if err != nil {
		return ownerquery.AccountPage{}, err
	}
	return result, nil
}
