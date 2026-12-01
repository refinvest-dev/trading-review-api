package delegation

import (
	"context"
	"strconv"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// CreateImportInput decodes the Import POST after checking the operation and current authority.
func (g *Gate) CreateImportInput(
	ctx context.Context,
	request owneradmission.Request,
	decode func() (command.Command, error),
) (importsession.SessionView, error) {
	var result importsession.SessionView
	err := g.runWithDecision(ctx, request, authority.ImportCreateProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.createImport == nil {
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
		result, err = g.createImport(ctx, input, revision)
		return err
	})
	if err != nil {
		return importsession.SessionView{}, err
	}
	return result, nil
}
