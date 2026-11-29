package owneradmission

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

// BookListQuery identifies a parent and page, never an authenticated owner.
type BookListQuery struct {
	AccountID string
	Page      int64
	Size      int32
}

// BookLister grants only the explicitly admitted ADR-088 metadata list.
type BookLister interface {
	ListBooks(context.Context, Request, BookListQuery) (ownerquery.BookPage, error)
}
