package composition

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

// bindOwnerRevision supplies the already verified receipt to the command for its transaction check.
func bindOwnerRevision(member string, revision int64) func(context.Context, string) (int64, error) {
	return func(ctx context.Context, owner string) (int64, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if owner != member {
			return 0, owneradmission.ErrMemberDenied
		}
		return revision, nil
	}
}
