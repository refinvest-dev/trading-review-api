package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) DeleteAccountInput(
	ctx context.Context, request owneradmission.Request, decode func() (accountdelete.Input, error),
) (accountdelete.Receipt, error) {
	var receipt accountdelete.Receipt
	err := g.runWithDecision(ctx, request, authority.AccountDeleteProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.deleteAccount == nil {
			return accountdelete.ErrUnavailable
		}
		input, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		owner, ownerErr := strconv.ParseInt(decision.MemberID, 10, 64)
		revision, revisionErr := strconv.ParseInt(decision.PolicyRevision, 10, 64)
		if ownerErr != nil || revisionErr != nil || owner <= 0 || revision <= 0 {
			return owneradmission.ErrAuthorityUnavailable
		}
		cmd := accountdelete.Command{OwnerID: owner, AccountID: input.AccountID, Key: input.Key}
		receipt, err = g.deleteAccount(ctx, cmd, revision)
		return err
	})
	if err != nil {
		return accountdelete.Receipt{}, err
	}
	return receipt, nil
}
