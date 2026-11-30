package delegation

import (
	"context"
	"strconv"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// CreateAccountInput accepts data from the POST adapter after current authority.
// Command.OwnerID is set by the gate, never by the adapter's decoder.
func (g *Gate) CreateAccountInput(
	ctx context.Context,
	request owneradmission.Request,
	decode func() (command.Command, error),
) (command.Result, error) {
	var result command.Result
	err := g.runWithDecision(ctx, request, authority.AccountCreateProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.createAccount == nil {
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
		// runWithDecision has already checked the decimal positive int64 form.
		revision, err := strconv.ParseInt(decision.PolicyRevision, 10, 64)
		if err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}

		result, err = g.createAccount(ctx, input, revision)
		return err
	})
	if err != nil {
		return command.Result{}, err
	}
	return result, nil
}
