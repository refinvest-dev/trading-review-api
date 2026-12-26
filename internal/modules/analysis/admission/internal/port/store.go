// Package port is what analysis admission needs from storage inside its transaction.
package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// Store is bound to one admission transaction.
type Store interface {
	// LockMember rechecks the Member authority revision and keeps the Member row share locked.
	LockMember(ctx context.Context, ownerID, revision int64) error
	// ClaimKey claims the key for this transaction and returns zero, or returns the Run it is bound to.
	// A key whose Run a deletion removed is a payload conflict.
	ClaimKey(ctx context.Context, ownerID int64, key string) (int64, error)
	BindKey(ctx context.Context, ownerID int64, key string, runID int64) error
	LoadByID(ctx context.Context, ownerID, runID int64) (domain.Run, error)
	// LoadLive is the Run of a logical execution that has not failed. found is false when there is none.
	LoadLive(ctx context.Context, logicalKey string) (run domain.Run, found bool, err error)
	// LoadPublishedResult is the published result of a Run. found is false when it has none.
	LoadPublishedResult(ctx context.Context, runID int64) (result domain.PublishedResult, found bool, err error)
	// LatestFailedID is zero when the logical execution never failed.
	LatestFailedID(ctx context.Context, logicalKey string) (int64, error)
	// Insert stores the Run identity, the Run and its Dispatch.
	Insert(ctx context.Context, run domain.Run) error
}

// Source is what Record supplies about the Revision in the same transaction.
type Source struct {
	Lock        record.LockSource
	CountTrades record.CountTrades
}

// Tx runs one admission transaction with the Analysis store and the Record capabilities of it.
type Tx func(context.Context, func(context.Context, Store, Source) error) error
