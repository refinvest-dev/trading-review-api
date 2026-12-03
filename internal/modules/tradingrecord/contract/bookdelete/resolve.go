// Package bookdelete defines TradingRecord's transaction-bound contribution to Book deletion.
package bookdelete

import (
	"context"
	"errors"
	"time"
)

type Command struct {
	OwnerID string
	BookID  string
	Key     string
}

// Admission participates in the Workflow transaction after it has locked current
// Member authority. The Workflow must claim a new key before calling LockTarget.
type Admission struct {
	// A nil receipt means there is no visible existing mapping; it reserves no key.
	Replay     func(context.Context, Command) (*Receipt, error)
	LockTarget func(ctx context.Context, ownerID, bookID string) (Target, error)
}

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
	ErrInvalidArgument = errors.New("invalid Book deletion input")
	ErrInvalidKey      = errors.New("invalid Book deletion key")
	ErrNotFound        = errors.New("Book deletion target not found")
	ErrDeleted         = errors.New("Book deletion target blocked")
	ErrConflict        = errors.New("Book deletion key payload conflict")
	ErrIntegrity       = errors.New("Book deletion storage inconsistent")
	ErrUnavailable     = errors.New("Book deletion storage unavailable")
)
