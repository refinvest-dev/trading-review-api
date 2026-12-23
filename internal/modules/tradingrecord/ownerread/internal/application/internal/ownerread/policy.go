package ownerread

import (
	"errors"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func ParseIDs(request query.Request) (ident.OwnerID, int64, error) {
	owner, err := strconv.ParseInt(request.OwnerID, 10, 64)
	if err != nil || owner <= 0 || strconv.FormatInt(owner, 10) != request.OwnerID {
		return 0, 0, query.ErrInvalidArgument
	}

	id, err := strconv.ParseInt(request.ResourceID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != request.ResourceID {
		return 0, 0, query.ErrInvalidArgument
	}

	return ident.OwnerID(owner), id, nil
}

func AccessError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, lifecycle.ErrNotOwned):
		return query.ErrNotFound
	case errors.Is(err, lifecycle.ErrDeleted):
		return query.ErrDeleted
	default:
		return query.ErrUnavailable
	}
}
