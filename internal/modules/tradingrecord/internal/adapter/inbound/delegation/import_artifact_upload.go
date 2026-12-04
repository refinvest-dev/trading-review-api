package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) UploadImportArtifactInput(
	ctx context.Context, request owneradmission.Request, session string, read importartifact.ReadUpload,
) (importartifact.Result, error) {
	var result importartifact.Result
	err := g.runWithDecision(ctx, request, authority.ImportArtifactUploadProfile, func(ctx context.Context, decision authority.Decision) error {
		if read == nil || g.uploadArtifact == nil {
			return importartifact.ErrUnavailable
		}

		revision, err := strconv.ParseInt(decision.PolicyRevision, 10, 64)
		if err != nil || revision <= 0 {
			return owneradmission.ErrAuthorityUnavailable
		}
		result, err = g.uploadArtifact(ctx, decision.MemberID, session, revision, read)
		return err
	})
	if err != nil {
		return importartifact.Result{}, err
	}
	return result, nil
}
