// Package sessiondelete defines the in-process ImportSession deletion admission contract.
package sessiondelete

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
)

type Command struct {
	OwnerID   int64
	SessionID int64
	Key       string
}

// Input is what the request itself may choose. The owner comes from authority.
type Input struct {
	SessionID int64
	Key       string
}

// Target describes the Session locked for first admission. RevisionIDs are the
// published Revisions that leave with it.
type Target struct {
	AccountID   int64
	BookID      int64
	SessionID   int64
	Generation  int64
	Version     int64
	RevisionIDs []string
}

type Receipt struct {
	ID                 int64
	SessionID          int64
	RequestedScope     string // a replayed legacy request keeps its original spelling
	Generation         int64
	State              string
	Affected           AffectedResources
	RequestedAt        time.Time
	RevokedAt          time.Time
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

// Inventory captures a module's logical Run count and freezes it against the
// original receipt inside the same transaction.
type Inventory struct {
	Count   int64
	Persist func(context.Context, Receipt) error
}

type CaptureInventory func(ctx context.Context, ownerID int64, target Target) (Inventory, error)

type RelatedCounts struct {
	AnalysisRuns     int64
	ReprocessingRuns int64
}

// Admission is bound to a Workflow transaction and used after Member authority.
type Admission struct {
	// Replay claims the operation key and returns the original receipt when the
	// key or the Session already has one.
	Replay func(context.Context, Command) (*Receipt, error)
	// LockTarget locks the Account control and the live scope. It returns the
	// original receipt instead when one appeared while it waited.
	LockTarget func(context.Context, Command) (Target, *Receipt, error)
	// StoreNew requires the key and the target locked in this transaction.
	StoreNew func(context.Context, Command, Target, int64, RelatedCounts) (Receipt, error)
}

// ExecuteAuthorized takes a Member revision already checked by the authority.
// It prepares the request ID itself, after replay and the live target are checked.
type ExecuteAuthorized func(ctx context.Context, cmd Command, revision int64) (Receipt, error)

func (c Command) Validate() error {
	if c.OwnerID <= 0 || c.SessionID <= 0 {
		return ErrInvalidArgument
	}
	if !idempotency.ValidKey(c.Key) {
		return ErrInvalidKey
	}

	return nil
}

var (
	ErrInvalidArgument      = errors.New("invalid ImportSession deletion input")
	ErrInvalidKey           = errors.New("invalid ImportSession deletion key")
	ErrIDRequired           = errors.New("ImportSession deletion needs a request ID")
	ErrNotFound             = errors.New("ImportSession deletion target not found")
	ErrDeleted              = errors.New("ImportSession deletion target blocked")
	ErrConflict             = errors.New("ImportSession deletion key payload conflict")
	ErrConcurrent           = errors.New("concurrent ImportSession deletion change")
	ErrIntegrity            = errors.New("ImportSession deletion storage inconsistent")
	ErrUnavailable          = errors.New("ImportSession deletion storage unavailable")
	ErrAuthorityDenied      = errors.New("ImportSession deletion Member authority denied")
	ErrAuthorityUnavailable = errors.New("ImportSession deletion Member authority unavailable")
	ErrOutcomeUnknown       = errors.New("ImportSession deletion admission outcome unknown")
)
