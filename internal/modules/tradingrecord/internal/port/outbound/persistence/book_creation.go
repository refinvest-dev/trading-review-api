package persistence

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
)

type BookCreationClaim struct {
	New         bool
	BookID      book.ID
	Fingerprint string
}

// BookCreationStore locks Member authority before the request namespace and parent/Book rows.
// Claim holds a tentative reservation until commit. Replay reads metadata under the same locks.
type BookCreationStore interface {
	LockOwnerAuthority(context.Context, account.OwnerID, int64) error
	Lookup(context.Context, account.OwnerID, string) (BookCreationClaim, error)
	Claim(context.Context, account.OwnerID, string, string) (BookCreationClaim, error)
	LoadParentByID(context.Context, account.OwnerID, account.ID) (*account.Account, error)
	LoadReplayByID(context.Context, account.OwnerID, book.ID) (book.Snapshot, error)
	Insert(context.Context, *book.Book) (*book.Book, error)
	Complete(context.Context, account.OwnerID, string, book.ID) error
}

type BookCreationTx func(context.Context, func(context.Context, BookCreationStore) error) error
