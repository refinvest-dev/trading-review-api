package importing

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

func NewGetSession(read func(context.Context, account.OwnerID, importing.ID) (importsession.SessionView, error)) importsession.Get {
	return func(ctx context.Context, query importsession.Query) (importsession.SessionView, error) {
		owner, err := strconv.ParseInt(query.OwnerID, 10, 64)
		if err != nil || owner <= 0 || strconv.FormatInt(owner, 10) != query.OwnerID {
			return importsession.SessionView{}, importsession.ErrInvalidArgument
		}

		id, err := strconv.ParseInt(query.SessionID, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != query.SessionID {
			return importsession.SessionView{}, importsession.ErrInvalidArgument
		}

		return read(ctx, account.OwnerID(owner), importing.ID(id))
	}
}
