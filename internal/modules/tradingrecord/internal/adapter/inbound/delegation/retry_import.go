package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// RetryImportInput decodes the request only after the retry-scope delegation, caller and current Member
// authority have been accepted. The owner and the Member revision come from that decision, never from the request.
func (g *Gate) RetryImportInput(
	ctx context.Context, request owneradmission.Request, decode func() (importretry.Command, error),
) (importsession.SessionView, error) {
	var view importsession.SessionView
	err := g.runWithDecision(ctx, request, authority.ImportRetryProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.retryImport == nil {
			return importretry.ErrUnavailable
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

		input.OwnerID, input.MemberRevision = owner, revision
		view, err = g.retryImport(ctx, input)
		return err
	})
	if err != nil {
		return importsession.SessionView{}, err
	}

	return view, nil
}
