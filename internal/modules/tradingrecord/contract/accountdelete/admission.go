package accountdelete

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
)

type Command struct {
	OwnerID   int64
	AccountID int64
	Key       string
}

type Input struct {
	AccountID int64
	Key       string
}

// Target describes the live Account and version locked for first admission.
type Target struct {
	ID         int64
	Generation int64
	Version    int64
}

type Receipt struct {
	ID                 int64
	AccountID          int64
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

// Inventory captures a module's logical Run count and freezes its Account scope
// against the original receipt inside the same transaction.
type Inventory struct {
	Count   int64
	Persist func(context.Context, Receipt) error
}

type CaptureInventory func(context.Context, int64, Target) (Inventory, error)

type RelatedCounts struct {
	AnalysisRuns     int64
	ReprocessingRuns int64
}

// Admission is bound to a Workflow transaction. Replay locks the operation key
// after Member authority. First admission then locks the Account target.
type Admission struct {
	Replay     func(context.Context, Command) (*Receipt, error)
	LockTarget func(context.Context, Command) (Target, error)
	StoreNew   func(context.Context, Command, Target, int64, RelatedCounts) (Receipt, error)
}

type Execute func(ctx context.Context, cmd Command, revision, requestID int64) (Receipt, error)
type ExecuteAuthorized func(ctx context.Context, cmd Command, revision int64) (Receipt, error)

func (c Command) Validate() error {
	if c.OwnerID <= 0 || c.AccountID <= 0 {
		return ErrInvalidArgument
	}
	if !idempotency.ValidKey(c.Key) {
		return ErrInvalidKey
	}

	return nil
}

var (
	ErrInvalidArgument      = errors.New("invalid Account deletion input")
	ErrInvalidKey           = errors.New("invalid Account deletion key")
	ErrNotFound             = errors.New("Account deletion target not found")
	ErrDeleted              = errors.New("Account deletion target blocked")
	ErrConflict             = errors.New("Account deletion key payload conflict")
	ErrIntegrity            = errors.New("Account deletion storage inconsistent")
	ErrUnavailable          = errors.New("Account deletion storage unavailable")
	ErrAuthorityDenied      = errors.New("Account deletion Member authority denied")
	ErrAuthorityUnavailable = errors.New("Account deletion Member authority unavailable")
	ErrOutcomeUnknown       = errors.New("Account deletion admission outcome unknown")
)
