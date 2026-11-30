package delegation

import (
	"context"
	"strconv"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// CreateBookInput decodes the Book POST after checking the operation and current authority.
func (g *Gate) CreateBookInput(
	ctx context.Context,
	request owneradmission.Request,
	decode func() (command.Command, error),
) (command.Result, error) {
	var result command.Result
	err := g.runWithDecision(ctx, request, authority.BookCreateProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.createBook == nil {
			return command.ErrUnavailable
		}

		input, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		input.OwnerID = decision.MemberID
		revision, err := strconv.ParseInt(decision.PolicyRevision, 10, 64)
		if err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}
		result, err = g.createBook(ctx, input, revision)
		return err
	})
	if err != nil {
		return command.Result{}, err
	}
	return result, nil
}
