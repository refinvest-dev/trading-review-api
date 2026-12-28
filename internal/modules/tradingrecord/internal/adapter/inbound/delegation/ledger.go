package delegation

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) GetLedgerRevisionInput(
	ctx context.Context, request owneradmission.Request, decode func() (string, error),
) (ledgerrevision.Revision, error) {
	var result ledgerrevision.Revision
	err := g.run(ctx, request, authority.LedgerRevisionGetProfile, func(ctx context.Context, owner string) error {
		if decode == nil || g.getLedgerRevision == nil {
			return ledgerrevision.ErrUnavailable
		}

		id, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		result, err = g.getLedgerRevision(ctx, ledgerrevision.Query{OwnerID: owner, RevisionID: id})
		return err
	})
	if err != nil {
		return ledgerrevision.Revision{}, err
	}
	return result, nil
}

func (g *Gate) ListLedgerRevisionsInput(
	ctx context.Context, request owneradmission.Request, decode func() (owneradmission.LedgerRevisionListQuery, error),
) (ledgerrevision.Page, error) {
	var result ledgerrevision.Page
	err := g.run(ctx, request, authority.LedgerRevisionListProfile, func(ctx context.Context, owner string) error {
		if decode == nil || g.listLedgerRevisions == nil {
			return ledgerrevision.ErrUnavailable
		}

		input, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		result, err = g.listLedgerRevisions(ctx, ledgerrevision.ListQuery{
			OwnerID: owner, BookID: input.BookID, Page: input.Page, Size: input.Size,
		})
		return err
	})
	if err != nil {
		return ledgerrevision.Page{}, err
	}
	return result, nil
}
