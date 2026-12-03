package persistence

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
)

type BookDeletionStore interface {
	LockMemberAuthority(context.Context, account.OwnerID, int64) error
	LockKey(context.Context, account.OwnerID, string) error
	LockExistingKey(context.Context, account.OwnerID, string) (*BookDeletionMapping, error)
	LoadByID(context.Context, account.OwnerID, int64) (BookDeletionReceipt, error)
	LockTarget(context.Context, account.OwnerID, book.ID) (bookdelete.Target, error)
	StoreNew(context.Context, NewBookDeletion) error
}

type NewBookDeletion struct {
	ID          int64
	Owner       account.OwnerID
	Target      bookdelete.Target
	Key         string
	Fingerprint string
	Counts      bookdelete.RelatedCounts
}

type BookDeletionMapping struct {
	RequestID   int64
	Fingerprint string
}

type BookDeletionReceipt struct {
	bookdelete.Receipt
	Owner            account.OwnerID
	TargetType       string
	RequestedScope   string
	CheckpointsValid bool
}
