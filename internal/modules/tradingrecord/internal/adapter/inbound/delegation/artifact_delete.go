package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// DeleteArtifactInput decodes the bounded request only after the Raw-only
// delegation, caller and current Member authority have been accepted.
func (g *Gate) DeleteArtifactInput(
	ctx context.Context, request owneradmission.Request, decode func() (artifactdelete.Input, error),
) (artifactdelete.Receipt, error) {
	var receipt artifactdelete.Receipt
	err := g.runWithDecision(ctx, request, authority.ImportArtifactDeleteProfile, func(ctx context.Context, decision authority.Decision) error {
		if decode == nil || g.deleteArtifact == nil {
			return artifactdelete.ErrUnavailable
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
		cmd := artifactdelete.Command{OwnerID: owner, ArtifactID: input.ArtifactID, Key: input.Key}
		receipt, err = g.deleteArtifact(ctx, cmd, revision)
		return err
	})
	if err != nil {
		return artifactdelete.Receipt{}, err
	}
	return receipt, nil
}
