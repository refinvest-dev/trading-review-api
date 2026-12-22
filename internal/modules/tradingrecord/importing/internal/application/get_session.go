package application

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

func NewGetSession(read func(context.Context, account.OwnerID, importing.ID) (importsession.SessionView, error)) importsession.Get {
	return func(ctx context.Context, query importsession.Query) (importsession.SessionView, error) {
		owner, ok := parsePositiveID(query.OwnerID)
		if !ok {
			return importsession.SessionView{}, importsession.ErrInvalidArgument
		}

		id, ok := parsePositiveID(query.SessionID)
		if !ok {
			return importsession.SessionView{}, importsession.ErrInvalidArgument
		}

		return read(ctx, account.OwnerID(owner), importing.ID(id))
	}
}

func parsePositiveID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == value
}
