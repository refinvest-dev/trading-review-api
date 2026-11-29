package persistence

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

// AccountCreationClaim.New distinguishes a missing/just-inserted claim from a completed mapping.
// A replay with a zero ID is invalid; it must never be interpreted as permission to create.
type AccountCreationClaim struct {
	New         bool
	AccountID   account.ID
	Fingerprint string
}

// AccountCreationStore is a command capability, including its mutation-related loads.
// Lookup does not create a reservation. Claim/Insert/Complete share one actual transaction.
type AccountCreationStore interface {
	// LockOwnerAuthority rechecks the receipt and holds the Auth row lock through Tx end.
	LockOwnerAuthority(ctx context.Context, owner account.OwnerID, revision int64) error
	Lookup(context.Context, account.OwnerID, string) (AccountCreationClaim, error)
	Claim(context.Context, account.OwnerID, string, string) (AccountCreationClaim, error)
	LoadByID(context.Context, account.OwnerID, account.ID) (*account.Account, error)
	Insert(context.Context, *account.Account) (*account.Account, error)
	Complete(context.Context, account.OwnerID, string, account.ID) error
}

type AccountCreationTx func(context.Context, func(context.Context, AccountCreationStore) error) error
