package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// ValidateImportInput decodes the bounded request only after the validate-scope
// delegation, caller and current Member authority have been accepted. The owner and
// the Member revision come from that decision, never from the request.
func (g *Gate) ValidateImportInput(
	ctx context.Context, request owneradmission.Request, decode func() (importvalidate.Command, error),
) (importsession.SessionView, error) {
	var view importsession.SessionView
	err := g.runWithDecision(ctx, request, authority.ImportValidateProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.validateImport == nil {
			return importvalidate.ErrUnavailable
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
		view, err = g.validateImport(ctx, input)
		return err
	})
	if err != nil {
		return importsession.SessionView{}, err
	}

	return view, nil
}
