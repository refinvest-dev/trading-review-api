package application

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

func NewGetSession(read func(context.Context, ident.OwnerID, ident.SessionID) (importsession.SessionView, error)) importsession.Get {
	return func(ctx context.Context, query importsession.Query) (importsession.SessionView, error) {
		owner, ok := parsePositiveID(query.OwnerID)
		if !ok {
			return importsession.SessionView{}, importsession.ErrInvalidArgument
		}

		id, ok := parsePositiveID(query.SessionID)
		if !ok {
			return importsession.SessionView{}, importsession.ErrInvalidArgument
		}

		return read(ctx, ident.OwnerID(owner), ident.SessionID(id))
	}
}

func parsePositiveID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == value
}
