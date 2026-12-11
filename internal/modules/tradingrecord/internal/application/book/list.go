package book

import (
	"context"
	"errors"
	"math"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/internal/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type Lister struct {
	withTx    persistence.BookListTx
	authorize func(context.Context, account.OwnerID) error
}

func NewLister(
	withTx persistence.BookListTx,
	authorize func(context.Context, account.OwnerID) error,
) (*Lister, error) {
	if withTx == nil || authorize == nil {
		return nil, query.ErrUnavailable
	}

	return &Lister{withTx: withTx, authorize: authorize}, nil
}

func (s *Lister) Execute(ctx context.Context, request query.ListBooksQuery) (query.BookPage, error) {
	if s == nil || s.withTx == nil || s.authorize == nil {
		return query.BookPage{}, query.ErrUnavailable
	}

	if err := ctx.Err(); err != nil {
		return query.BookPage{}, err
	}

	owner, parentID, err := ownerread.ParseIDs(query.Request{
		OwnerID:    request.OwnerID,
		ResourceID: request.AccountID,
	})
	if err != nil {
		return query.BookPage{}, err
	}

	if request.Page < 0 || request.Size < 1 || request.Size > 100 {
		return query.BookPage{}, query.ErrInvalidArgument
	}
	if request.Page > math.MaxInt64/int64(request.Size) {
		return query.BookPage{}, query.ErrInvalidArgument
	}

	// The mandatory trusted authority callback runs outside the business Tx.
	// This does not implement a remote authority/revocation linearization protocol.
	if err := s.authorize(ctx, owner); err != nil {
		return query.BookPage{}, err
	}

	if err := ctx.Err(); err != nil {
		return query.BookPage{}, err
	}

	offset := request.Page * int64(request.Size)
	var result query.BookPage

	err = s.withTx(ctx, func(ctx context.Context, reader persistence.BookListReader) error {
		if reader == nil {
			return query.ErrUnavailable
		}

		snapshot, err := reader.ListBooks(ctx, owner, account.ID(parentID), offset, request.Size)
		if err != nil {
			return err
		}

		if snapshot.ParentDeleted {
			return query.ErrDeleted
		}
		if !snapshot.ParentFound {
			return query.ErrNotFound
		}
		if snapshot.Parent.ID != account.ID(parentID) {
			return query.ErrUnavailable
		}

		if err := ownerread.AccessError(snapshot.Parent.RequireRead(owner)); err != nil {
			return err
		}

		items, err := bookListItems(snapshot, owner, offset, request.Size)
		if err != nil {
			return err
		}

		result = query.BookPage{
			Items: items,
			Page:  request.Page,
			Size:  request.Size,
			Total: snapshot.Total,
		}
		return nil
	})
	if err != nil {
		return query.BookPage{}, err
	}

	return result, nil
}

func bookListItems(
	snapshot persistence.BookListSnapshot,
	owner account.OwnerID,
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
	seenIDs := make(map[book.ID]struct{}, len(snapshot.Items))
	var previousID book.ID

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
