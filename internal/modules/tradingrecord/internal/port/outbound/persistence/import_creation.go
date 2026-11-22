package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
)

type ImportCreationClaim struct {
	New         bool
	SessionID   importing.ID
	Fingerprint string
}

// ImportCreationReceipt is a bounded command value, not a restored Session or full view.
type ImportCreationReceipt struct {
	ID                   importing.ID
	BookID               book.ID
	Owner                account.OwnerID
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
	Lookup(context.Context, account.OwnerID, string) (ImportCreationClaim, error)
	AcquireFence(context.Context, account.OwnerID, string) (ImportCreationClaim, error)
	LoadParentByBookID(context.Context, account.OwnerID, book.ID) (*book.Book, error)
	LoadCreationReceiptByID(context.Context, account.OwnerID, importing.ID) (ImportCreationReceipt, error)
	Insert(context.Context, *importing.Session, pinport.PreparedSelection) (ImportCreationReceipt, error)
	Complete(context.Context, account.OwnerID, string, importing.ID, string) error
}

type ImportCreationTx func(context.Context, func(context.Context, ImportCreationStore) error) error

// ErrNoCreationReceipt is an internal rollback control, never a public error.
// Only an exact, clean Runner outcome permits preparation-error fallback.
var ErrNoCreationReceipt = errors.New("no creation receipt after namespace fence")
