package delegation

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) ListBooks(
	ctx context.Context,
	request owneradmission.Request,
	input owneradmission.BookListQuery,
) (ownerquery.BookPage, error) {
	return g.ListBooksInput(ctx, request, func() (owneradmission.BookListQuery, error) { return input, nil })
}

// ListBooksInput authenticates and checks current authority before decoding resource input.
func (g *Gate) ListBooksInput(
	ctx context.Context,
	request owneradmission.Request,
	decode func() (owneradmission.BookListQuery, error),
) (ownerquery.BookPage, error) {
	var result ownerquery.BookPage
	err := g.run(ctx, request, authority.BookListProfile, func(ctx context.Context, member string) error {
		if decode == nil || g.listBooks == nil {
			return ownerquery.ErrUnavailable
		}

		input, err := decode()
		if err != nil {
			return err
		}
		if !positiveID(input.AccountID) || input.Page < 0 || input.Page > math.MaxInt32 || input.Size < 1 || input.Size > 100 {
			return ownerquery.ErrInvalidArgument
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		result, err = g.listBooks(ctx, ownerquery.ListBooksQuery{
			OwnerID: member, AccountID: input.AccountID, Page: input.Page, Size: input.Size,
		})
		return err
	})
	if err != nil {
		return ownerquery.BookPage{}, err
	}
	return result, nil
}
