package port

import (
	"context"
	"errors"
	"time"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type ImportCreationClaim struct {
	New         bool
	SessionID   ident.SessionID
	Fingerprint string
}

// ImportCreationReceipt is a bounded command value, not a restored Session or full view.
type ImportCreationReceipt struct {
	ID                   ident.SessionID
	BookID               ident.BookID
	Owner                ident.OwnerID
	SourceTimezone       string
	ReviewTimezone       string
	DeclaredPositionMode string
	Pins                 pinport.PinnedValues
	Origin               pinport.NativeOrigin
	Status               string
	Generation           int64
	DeletionPending      bool
	Version              int64
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type ImportCreationStore interface {
	Lookup(context.Context, ident.OwnerID, string) (ImportCreationClaim, error)
	AcquireFence(context.Context, ident.OwnerID, string) (ImportCreationClaim, error)
	LoadParentByBookID(context.Context, ident.OwnerID, ident.BookID) (*book.Book, error)
	LoadCreationReceiptByID(context.Context, ident.OwnerID, ident.SessionID) (ImportCreationReceipt, error)
	Insert(context.Context, *importing.Session, pinport.PreparedSelection) (ImportCreationReceipt, error)
	Complete(context.Context, ident.OwnerID, string, ident.SessionID, string) error
}

type ImportCreationTx func(context.Context, func(context.Context, ImportCreationStore) error) error

// ErrNoCreationReceipt is an internal rollback control, never a public error.
// Only an exact, clean Runner outcome permits preparation-error fallback.
var ErrNoCreationReceipt = errors.New("no creation receipt after namespace fence")
