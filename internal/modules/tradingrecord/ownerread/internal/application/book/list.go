package book

import (
	"context"
	"errors"
	"math"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/internal/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

type Lister struct {
	withTx    port.BookListTx
	authorize func(context.Context, ident.OwnerID) error
}

func NewLister(
	withTx port.BookListTx,
	authorize func(context.Context, ident.OwnerID) error,
) (*Lister, error) {
	if withTx == nil || authorize == nil {
		return nil, query.ErrUnavailable
	}

	return &Lister{withTx: withTx, authorize: authorize}, nil
}

func (s *Lister) Execute(ctx context.Context, request query.ListBooksQuery) (query.BookPage, error) {
	if !s.ready() {
		return query.BookPage{}, query.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return query.BookPage{}, err
	}

	req, err := parseList(request)
	if err != nil {
		return query.BookPage{}, err
	}

	// The mandatory trusted authority callback runs outside the business Tx.
	// This does not implement a remote authority/revocation linearization protocol.
	if err := s.authorizeOwner(ctx, req.owner); err != nil {
		return query.BookPage{}, err
	}

	return s.readPage(ctx, req)
}

func (s *Lister) ready() bool {
	return s != nil && s.withTx != nil && s.authorize != nil
}

// listRequest is a query whose form was checked.
type listRequest struct {
	owner    ident.OwnerID
	parentID ident.AccountID
	page     int64
	size     int32
	offset   int64
}

func parseList(request query.ListBooksQuery) (listRequest, error) {
	owner, parentID, err := ownerread.ParseIDs(query.Request{
		OwnerID:    request.OwnerID,
		ResourceID: request.AccountID,
	})
	if err != nil {
		return listRequest{}, err
	}

	if request.Page < 0 || request.Size < 1 || request.Size > 100 {
		return listRequest{}, query.ErrInvalidArgument
	}
	if request.Page > math.MaxInt64/int64(request.Size) {
		return listRequest{}, query.ErrInvalidArgument
	}

	return listRequest{
		owner:    owner,
		parentID: ident.AccountID(parentID),
		page:     request.Page,
		size:     request.Size,
		offset:   request.Page * int64(request.Size),
	}, nil
}

func (s *Lister) authorizeOwner(ctx context.Context, owner ident.OwnerID) error {
	if err := s.authorize(ctx, owner); err != nil {
		return err
	}

	return ctx.Err()
}

// readPage runs the only transaction. Its page counts only after the commit succeeds.
func (s *Lister) readPage(ctx context.Context, req listRequest) (query.BookPage, error) {
	var result query.BookPage
	err := s.withTx(ctx, func(ctx context.Context, reader port.BookListReader) error {
		if reader == nil {
			return query.ErrUnavailable
		}

		snapshot, err := reader.ListBooks(ctx, req.owner, req.parentID, req.offset, req.size)
		if err != nil {
			return err
		}

		// Parent errors take precedence over a corrupt page.
		if err := requireParent(snapshot, req); err != nil {
			return err
		}

		items, err := bookListItems(snapshot, req.owner, req.offset, req.size)
		if err != nil {
			return err
		}

		result = query.BookPage{
			Items: items,
			Page:  req.page,
			Size:  req.size,
			Total: snapshot.Total,
		}
		return nil
	})
	if err != nil {
		return query.BookPage{}, err
	}

	return result, nil
}

func requireParent(snapshot port.BookListSnapshot, req listRequest) error {
	if snapshot.ParentDeleted {
		return query.ErrDeleted
	}
	if !snapshot.ParentFound {
		return query.ErrNotFound
	}
	if snapshot.Parent.ID != req.parentID {
		return query.ErrUnavailable
	}

	return ownerread.AccessError(snapshot.Parent.RequireRead(req.owner))
}

func bookListItems(
	snapshot port.BookListSnapshot,
	owner ident.OwnerID,
	offset int64,
	size int32,
) ([]query.Book, error) {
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

	items := make([]query.Book, 0, len(snapshot.Items))
	seenIDs := make(map[ident.BookID]struct{}, len(snapshot.Items))
	var previousID ident.BookID

	for i, item := range snapshot.Items {
		if err := item.Scope.RequireRead(owner, snapshot.Parent); err != nil {
			return nil, errors.Join(query.ErrUnavailable, err)
		}

		if _, duplicate := seenIDs[item.Scope.ID]; duplicate {
			return nil, query.ErrUnavailable
		}

		seenIDs[item.Scope.ID] = struct{}{}

		view := item.View
		if view.ID != strconv.FormatInt(int64(item.Scope.ID), 10) ||
			view.AccountID != strconv.FormatInt(int64(snapshot.Parent.ID), 10) ||
			view.Venue != item.Scope.Venue ||
			view.Status != string(item.Scope.Status) ||
			view.ProductFamily != item.Scope.ProductFamily ||
			view.PositionMode != item.Scope.PositionMode ||
			view.SettlementAsset != item.Scope.SettlementAsset {
			return nil, query.ErrUnavailable
		}
		if view.DisplayName == "" || view.ReviewTimezone == "" ||
			view.CreatedAt.IsZero() || view.CreatedAt.Year() < 1 || view.CreatedAt.Year() > 9999 {
			return nil, query.ErrUnavailable
		}

		if i > 0 {
			previous := items[i-1]
			if previous.CreatedAt.Before(view.CreatedAt) ||
				(previous.CreatedAt.Equal(view.CreatedAt) && previousID <= item.Scope.ID) {
				return nil, query.ErrUnavailable
			}
		}

		previousID = item.Scope.ID
		items = append(items, view)
	}

	return items, nil
}
