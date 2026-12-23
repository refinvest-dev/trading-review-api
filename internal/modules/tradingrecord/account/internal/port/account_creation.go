package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

// AccountCreationClaim.New distinguishes a missing/just-inserted claim from a completed mapping.
// A replay with a zero ID is invalid; it must never be interpreted as permission to create.
type AccountCreationClaim struct {
	New         bool
	AccountID   ident.AccountID
	Fingerprint string
}

// AccountCreationStore is a command capability, including its mutation-related loads.
// Lookup does not create a reservation. Claim/Insert/Complete share one actual transaction.
type AccountCreationStore interface {
	// LockOwnerAuthority rechecks the receipt and holds the Auth row lock through Tx end.
	LockOwnerAuthority(ctx context.Context, owner ident.OwnerID, revision int64) error
	Lookup(context.Context, ident.OwnerID, string) (AccountCreationClaim, error)
	Claim(context.Context, ident.OwnerID, string, string) (AccountCreationClaim, error)
	LoadByID(context.Context, ident.OwnerID, ident.AccountID) (*account.Account, error)
	Insert(context.Context, *account.Account) (*account.Account, error)
	Complete(context.Context, ident.OwnerID, string, ident.AccountID) error
}

type AccountCreationTx func(context.Context, func(context.Context, AccountCreationStore) error) error
