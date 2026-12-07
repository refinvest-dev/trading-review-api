package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) DeleteBookInput(
	ctx context.Context,
	request owneradmission.Request,
	decode func() (bookdelete.Input, error),
) (bookdelete.Receipt, error) {
	var receipt bookdelete.Receipt
	err := g.runWithDecision(ctx, request, authority.BookDeleteProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.deleteBook == nil {
			return bookdelete.ErrUnavailable
		}
		input, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		revision, err := strconv.ParseInt(decision.PolicyRevision, 10, 64)
		if err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}
		cmd := bookdelete.Command{OwnerID: decision.MemberID, BookID: input.BookID, Key: input.Key}
		receipt, err = g.deleteBook(ctx, cmd, revision)
		return err
	})
	if err != nil {
		return bookdelete.Receipt{}, err
	}

	return receipt, nil
}
