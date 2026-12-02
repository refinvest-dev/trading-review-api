package delegation

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func (g *Gate) GetImportSessionInput(
	ctx context.Context, request owneradmission.Request, decode func() (string, error),
) (importsession.SessionView, error) {
	var result importsession.SessionView
	err := g.run(ctx, request, authority.ImportSessionGetProfile, func(ctx context.Context, owner string) error {
		if decode == nil || g.getImportSession == nil {
			return importsession.ErrUnavailable
		}

		id, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		result, err = g.getImportSession(ctx, importsession.Query{OwnerID: owner, SessionID: id})
		return err
	})
	if err != nil {
		return importsession.SessionView{}, err
	}
	return result, nil
}

func (g *Gate) ListImportSessionsInput(
	ctx context.Context, request owneradmission.Request, decode func() (owneradmission.ImportSessionListQuery, error),
) (importsession.Page, error) {
	var result importsession.Page
	err := g.run(ctx, request, authority.ImportSessionListProfile, func(ctx context.Context, owner string) error {
		if decode == nil || g.listImportSessions == nil {
			return importsession.ErrUnavailable
		}

		input, err := decode()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		result, err = g.listImportSessions(ctx, importsession.ListQuery{
			OwnerID: owner, BookID: input.BookID, Page: input.Page, Size: input.Size,
		})
		return err
	})
	if err != nil {
		return importsession.Page{}, err
	}
	return result, nil
}
