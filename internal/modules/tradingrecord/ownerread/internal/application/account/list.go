package account

import (
	"context"
	"errors"
	"math"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

type Lister struct {
	withTx    port.AccountListTx
	authorize func(context.Context, ident.OwnerID) error
}

func NewLister(
	withTx port.AccountListTx,
	authorize func(context.Context, ident.OwnerID) error,
) (*Lister, error) {
	if withTx == nil || authorize == nil {
		return nil, query.ErrUnavailable
	}

	return &Lister{withTx: withTx, authorize: authorize}, nil
}

func (s *Lister) Execute(ctx context.Context, request query.ListAccountsQuery) (query.AccountPage, error) {
	if !s.ready() {
		return query.AccountPage{}, query.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return query.AccountPage{}, err
	}

	req, err := parseList(request)
	if err != nil {
		return query.AccountPage{}, err
	}

	// Remote authority is mandatory and is checked outside the DB transaction.
	// Its callback does not establish a revocation/commit linearization protocol.
	if err := s.authorizeOwner(ctx, req.owner); err != nil {
		return query.AccountPage{}, err
	}

	return s.readPage(ctx, req)
}

func (s *Lister) ready() bool {
	return s != nil && s.withTx != nil && s.authorize != nil
}

// listRequest is a query whose form was checked.
type listRequest struct {
	owner  ident.OwnerID
	page   int64
	size   int32
	offset int64
}

func parseList(request query.ListAccountsQuery) (listRequest, error) {
	ownerID, err := strconv.ParseInt(request.OwnerID, 10, 64)
	if err != nil ||
		ownerID <= 0 ||
		strconv.FormatInt(ownerID, 10) != request.OwnerID ||
		request.Page < 0 ||
		request.Size < 1 ||
		request.Size > 100 ||
		request.Page > math.MaxInt64/int64(request.Size) {
		return listRequest{}, query.ErrInvalidArgument
	}

	return listRequest{
		owner:  ident.OwnerID(ownerID),
		page:   request.Page,
		size:   request.Size,
		offset: request.Page * int64(request.Size),
	}, nil
}

func (s *Lister) authorizeOwner(ctx context.Context, owner ident.OwnerID) error {
	if err := s.authorize(ctx, owner); err != nil {
		return err
	}

	return ctx.Err()
}

// readPage runs the only transaction. Its page counts only after the commit succeeds.
func (s *Lister) readPage(ctx context.Context, req listRequest) (query.AccountPage, error) {
	var result query.AccountPage
	err := s.withTx(ctx, func(ctx context.Context, reader port.AccountListReader) error {
		if reader == nil {
			return query.ErrUnavailable
		}

		snapshot, err := reader.ListAccounts(ctx, req.owner, req.offset, req.size)
		if err != nil {
			return err
		}

		items, err := accountListItems(snapshot, req.owner, req.offset, req.size)
		if err != nil {
			return err
		}

		result = query.AccountPage{
			Items: items,
			Page:  req.page,
			Size:  req.size,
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
	snapshot port.AccountListSnapshot,
	owner ident.OwnerID,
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
	seenIDs := make(map[ident.AccountID]struct{}, len(snapshot.Items))
	var previousID ident.AccountID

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
