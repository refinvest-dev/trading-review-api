package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

type BookCreationClaim struct {
	New         bool
	BookID      ident.BookID
	Fingerprint string
}

// BookCreationStore locks Member authority before the request namespace and parent/Book rows.
// Claim holds a tentative reservation until commit. Replay reads metadata under the same locks.
type BookCreationStore interface {
	LockOwnerAuthority(context.Context, ident.OwnerID, int64) error
	Lookup(context.Context, ident.OwnerID, string) (BookCreationClaim, error)
	Claim(context.Context, ident.OwnerID, string, string) (BookCreationClaim, error)
	LoadParentByID(context.Context, ident.OwnerID, ident.AccountID) (*account.Account, error)
	LoadReplayByID(context.Context, ident.OwnerID, ident.BookID) (bookstate.Snapshot, error)
	Insert(context.Context, *domain.Book) (*domain.Book, error)
	Complete(context.Context, ident.OwnerID, string, ident.BookID) error
}

type BookCreationTx func(context.Context, func(context.Context, BookCreationStore) error) error
