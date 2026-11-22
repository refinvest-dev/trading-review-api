package ownerquery

import (
	"context"
	"errors"
	"math"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type AccountListService struct {
	withTx    persistence.AccountListTx
	authorize func(context.Context, account.OwnerID) error
}

func NewAccountList(
	withTx persistence.AccountListTx,
	authorize func(context.Context, account.OwnerID) error,
) (*AccountListService, error) {
	if withTx == nil || authorize == nil {
		return nil, query.ErrUnavailable
	}

	return &AccountListService{withTx: withTx, authorize: authorize}, nil
}

func (s *AccountListService) Execute(ctx context.Context, request query.ListAccountsQuery) (query.AccountPage, error) {
	if s == nil || s.withTx == nil || s.authorize == nil {
		return query.AccountPage{}, query.ErrUnavailable
	}

	if err := ctx.Err(); err != nil {
		return query.AccountPage{}, err
	}

	ownerID, err := strconv.ParseInt(request.OwnerID, 10, 64)
	if err != nil ||
		ownerID <= 0 ||
		strconv.FormatInt(ownerID, 10) != request.OwnerID ||
		request.Page < 0 ||
		request.Size < 1 ||
		request.Size > 100 ||
		request.Page > math.MaxInt64/int64(request.Size) {
		return query.AccountPage{}, query.ErrInvalidArgument
	}

	owner := account.OwnerID(ownerID)
	// Remote authority is mandatory and is checked outside the DB transaction.
	// Its callback does not establish a revocation/commit linearization protocol.
	if err := s.authorize(ctx, owner); err != nil {
		return query.AccountPage{}, err
	}

	if err := ctx.Err(); err != nil {
		return query.AccountPage{}, err
	}

	offset := request.Page * int64(request.Size)
	var result query.AccountPage
	err = s.withTx(ctx, func(ctx context.Context, reader persistence.AccountListReader) error {
		if reader == nil {
			return query.ErrUnavailable
		}

		snapshot, err := reader.ListAccounts(ctx, owner, offset, request.Size)
		if err != nil {
			return err
		}

		items, err := accountListItems(snapshot, owner, offset, request.Size)
		if err != nil {
			return err
		}

		result = query.AccountPage{
			Items: items,
			Page:  request.Page,
			Size:  request.Size,
			Total: snapshot.Total,
		}
		return nil
	})
	if err != nil {
		return query.AccountPage{}, err
	}

	return result, nil
}

func accountListItems(
	snapshot persistence.AccountListSnapshot,
	owner account.OwnerID,
	offset int64,
	size int32,
) ([]query.Account, error) {
	if snapshot.Total < 0 {
		return nil, query.ErrUnavailable
	}

	expected := int64(0)
	if offset < snapshot.Total {
		expected = min(int64(size), snapshot.Total-offset)
	}
	if int64(len(snapshot.Items)) != expected {
		return nil, query.ErrUnavailable
	}

	items := make([]query.Account, 0, len(snapshot.Items))
	seenIDs := make(map[account.ID]struct{}, len(snapshot.Items))
	var previousID account.ID

	for i, item := range snapshot.Items {
		if err := item.Scope.RequireRead(owner); err != nil {
			return nil, errors.Join(query.ErrUnavailable, err)
		}

		if _, duplicate := seenIDs[item.Scope.ID]; duplicate {
			return nil, query.ErrUnavailable
		}

		seenIDs[item.Scope.ID] = struct{}{}
		view := item.View
		if view.ID != strconv.FormatInt(int64(item.Scope.ID), 10) ||
			view.Venue != item.Scope.Venue ||
			view.Status != string(item.Scope.Status) ||
			view.DisplayName == "" ||
			view.CreatedAt.IsZero() ||
			view.CreatedAt.Year() < 1 ||
			view.CreatedAt.Year() > 9999 {
			return nil, query.ErrUnavailable
		}

		if i > 0 {
			previous := items[i-1]
			if previous.CreatedAt.Before(view.CreatedAt) ||
				(previous.CreatedAt.Equal(view.CreatedAt) &&
					previousID <= item.Scope.ID) {
				return nil, query.ErrUnavailable
			}
		}

		previousID = item.Scope.ID
		items = append(items, view)
	}

	return items, nil
}
