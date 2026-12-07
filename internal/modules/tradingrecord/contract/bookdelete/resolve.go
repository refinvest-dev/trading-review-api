// Package bookdelete defines TradingRecord's transaction-bound contribution to Book deletion.
package bookdelete

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
)

type Command struct {
	OwnerID string
	BookID  string
	Key     string
}

type Input struct {
	BookID string
	Key    string
}

type Execute func(context.Context, Command, int64) (Receipt, error)

func (c Command) Validate() error {
	for _, value := range []string{c.OwnerID, c.BookID} {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != value {
			return ErrInvalidArgument
		}
	}
	if !idempotency.ValidKey(c.Key) {
		return ErrInvalidKey
	}

	return nil
}

// Admission supplies capabilities bound to the Workflow transaction.
type Admission struct {
	LockMemberAuthority func(ctx context.Context, ownerID string, revision int64) error
	LockKey             func(ctx context.Context, command Command) error
	// Callers lock Member authority and the key before checking for a replay or a new target.
	Replay     func(context.Context, Command) (*Receipt, error)
	LockTarget func(ctx context.Context, ownerID, bookID string) (Target, error)
	// StoreNew requires the new target and key already locked in this transaction.
	StoreNew func(context.Context, Command, Target, int64, RelatedCounts) (Receipt, error)
}

// RelatedCounts are supplied by the respective Analysis and Reprocessing inventory participants.
type RelatedCounts struct {
	AnalysisRuns     int64
	ReprocessingRuns int64
}

// BookInventory is captured under the Record Book Guard. Persist uses the
// capture transaction and attaches the cleanup intent to the new receipt.
type BookInventory struct {
	Count   int64
	Persist func(context.Context, Receipt) error
}

type CaptureBookInventory func(context.Context, Command, Target) (BookInventory, error)

// Target describes the Book locked for a potential new admission.
type Target struct {
	AccountID  int64
	BookID     int64
	Generation int64
}

type Receipt struct {
	ID                 int64
	BookID             int64
	Generation         int64
	State              string
	Affected           AffectedResources
	RevokedAt          time.Time
	RequestedAt        time.Time
	UpdatedAt          time.Time
	BackupPurgeDueAt   time.Time
	CompletedAt        *time.Time
	FailureCode        *string
	VerifiedComponents []string
}

type AffectedResources struct {
	Accounts         int64
	Books            int64
	ImportSessions   int64
	Artifacts        int64
	LedgerRevisions  int64
	AnalysisRuns     int64
	ReprocessingRuns int64
	SnapshotStatus   string
}

var (
	ErrInvalidArgument      = errors.New("invalid Book deletion input")
	ErrInvalidKey           = errors.New("invalid Book deletion key")
	ErrNotFound             = errors.New("Book deletion target not found")
	ErrDeleted              = errors.New("Book deletion target blocked")
	ErrConflict             = errors.New("Book deletion key payload conflict")
	ErrIntegrity            = errors.New("Book deletion storage inconsistent")
	ErrUnavailable          = errors.New("Book deletion storage unavailable")
	ErrAuthorityDenied      = errors.New("Book deletion Member authority denied")
	ErrAuthorityUnavailable = errors.New("Book deletion Member authority unavailable")
	ErrOutcomeUnknown       = errors.New("Book deletion admission outcome unknown")
)
