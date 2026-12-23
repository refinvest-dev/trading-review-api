package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

type BookDeletionStore interface {
	LockMemberAuthority(context.Context, ident.OwnerID, int64) error
	LockKey(context.Context, ident.OwnerID, string) error
	LockExistingKey(context.Context, ident.OwnerID, string) (*BookDeletionMapping, error)
	LoadByID(context.Context, ident.OwnerID, int64) (BookDeletionReceipt, error)
	LockTarget(context.Context, ident.OwnerID, ident.BookID) (bookdelete.Target, error)
	StoreNew(context.Context, NewBookDeletion) error
}

type NewBookDeletion struct {
	ID          int64
	Owner       ident.OwnerID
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
	Owner            ident.OwnerID
	TargetType       string
	RequestedScope   string
	CheckpointsValid bool
}
