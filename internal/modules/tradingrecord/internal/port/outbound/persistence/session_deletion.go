package persistence

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
)

type SessionDeletionStore interface {
	// Claim inserts the operation key or locks the mapping that already holds it.
	Claim(context.Context, sessiondelete.Command, string) (SessionDeletionClaim, error)
	// FindOriginal returns zero when the Session has no original request.
	FindOriginal(context.Context, sessiondelete.Command) (int64, error)
	LoadByID(ctx context.Context, ownerID, requestID int64) (SessionDeletionReceipt, error)
	// LockTarget returns the original request ID instead of a target when one
	// appeared while it waited for the Account control.
	LockTarget(context.Context, sessiondelete.Command) (sessiondelete.Target, int64, error)
	StoreNew(context.Context, sessiondelete.Command, sessiondelete.Target, int64, sessiondelete.RelatedCounts) error
	CompleteKey(context.Context, sessiondelete.Command, int64) error
}

type SessionDeletionClaim struct {
	New         bool
	RequestID   int64
	Fingerprint string
}

type SessionDeletionReceipt struct {
	sessiondelete.Receipt
	OwnerID          int64
	TargetType       string
	RequestedScope   string
	CheckpointsValid bool
}
