package application

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
)

func NewListSessions(
	read func(ctx context.Context, owner account.OwnerID, bookID book.ID, offset int64, size int32) ([]importsession.SessionView, int64, error),
) importsession.List {
	return func(ctx context.Context, query importsession.ListQuery) (importsession.Page, error) {
		owner, ownerOK := parsePositiveID(query.OwnerID)
		bookID, bookOK := parsePositiveID(query.BookID)
		if !ownerOK || !bookOK || query.Page < 0 || query.Page > importsession.MaxPage ||
			query.Size < 1 || query.Size > importsession.MaxPageSize {
			return importsession.Page{}, importsession.ErrInvalidArgument
		}

		offset := query.Page * int64(query.Size)
		items, total, err := read(ctx, account.OwnerID(owner), book.ID(bookID), offset, query.Size)
		if err != nil {
			return importsession.Page{}, err
		}

		if total < 0 || items == nil {
			return importsession.Page{}, importsession.ErrIntegrity
		}
		expected := min(int64(query.Size), max(total-offset, 0))
		if int64(len(items)) != expected {
			return importsession.Page{}, importsession.ErrIntegrity
		}

		return importsession.Page{Items: items, Page: query.Page, Size: query.Size, Total: total}, nil
	}
}
