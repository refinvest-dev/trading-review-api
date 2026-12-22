package ownerread

import (
	"errors"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func ParseIDs(request query.Request) (account.OwnerID, int64, error) {
	owner, err := strconv.ParseInt(request.OwnerID, 10, 64)
	if err != nil || owner <= 0 || strconv.FormatInt(owner, 10) != request.OwnerID {
		return 0, 0, query.ErrInvalidArgument
	}

	id, err := strconv.ParseInt(request.ResourceID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != request.ResourceID {
		return 0, 0, query.ErrInvalidArgument
	}

	return account.OwnerID(owner), id, nil
}

func AccessError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, account.ErrNotOwned):
		return query.ErrNotFound
	case errors.Is(err, account.ErrDeleted):
		return query.ErrDeleted
	default:
		return query.ErrUnavailable
	}
}
