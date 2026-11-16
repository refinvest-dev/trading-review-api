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

// BookCreationStore locks the request namespace before parent/Book rows. Claim creates only
// tentative transaction-local state, not a committed reservation or an admission decision.
type BookCreationStore interface {
	Lookup(context.Context, account.OwnerID, string) (BookCreationClaim, error)
	Claim(context.Context, account.OwnerID, string, string) (BookCreationClaim, error)
	LoadParentByID(context.Context, account.OwnerID, account.ID) (*account.Account, error)
	LoadByID(context.Context, account.OwnerID, book.ID) (*book.Book, error)
	Insert(context.Context, *book.Book) (*book.Book, error)
	Complete(context.Context, account.OwnerID, string, book.ID) error
}

type BookCreationTx func(context.Context, func(context.Context, BookCreationStore) error) error
