package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// DeleteImportSessionInput decodes the bounded request only after the ImportSession
// DELETE delegation, caller and current Member authority have been accepted.
func (g *Gate) DeleteImportSessionInput(
	ctx context.Context, request owneradmission.Request, decode func() (sessiondelete.Input, error),
) (sessiondelete.Receipt, error) {
	var receipt sessiondelete.Receipt
	err := g.runWithDecision(ctx, request, authority.ImportSessionDeleteProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.deleteSession == nil {
			return sessiondelete.ErrUnavailable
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
		cmd := sessiondelete.Command{OwnerID: owner, SessionID: input.SessionID, Key: input.Key}
		receipt, err = g.deleteSession(ctx, cmd, revision)
		return err
	})
	if err != nil {
		return sessiondelete.Receipt{}, err
	}
	return receipt, nil
}
