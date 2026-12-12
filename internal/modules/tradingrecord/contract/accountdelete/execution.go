package accountdelete

import (
	"context"
	"errors"
	"time"
)

const (
	PhaseRequested      = "REQUESTED"
	PhaseCancellingJobs = "CANCELLING_JOBS"
)

// Lease authorizes only its Account request. Token is opaque and must not be logged.
type Lease struct {
	RequestID  int64
	OwnerID    int64
	AccountID  int64
	Generation int64
	Version    int64
	Phase      string
	Token      [16]byte
	ExpiresAt  time.Time
}

type BookDisposition string

const (
	BookInternal         BookDisposition = "INTERNAL"
	BookWaiting          BookDisposition = "WAITING"
	BookProofRequired    BookDisposition = "PROOF_REQUIRED"
	BookRecoveryRequired BookDisposition = "RECOVERY_REQUIRED"
)

type BookWork struct {
	BookID               int64
	Generation           int64
	IndependentRequestID *int64
	Disposition          BookDisposition
	ProofRecorded        bool
}

// Plan is a bounded discovery result. It provides no authority to purge or mark absence.
type Plan struct {
	Lease           Lease
	ExecuteBefore   time.Time
	Books           []BookWork
	HasMore         bool
	HasUnboundBooks bool
}

type DeferResult struct {
	NextAttemptAt *time.Time
	Failed        bool
}

type Execution struct {
	Claim func(context.Context, time.Duration) (*Lease, error)
	Plan  func(ctx context.Context, lease Lease, afterBookID int64, limit int) (Plan, error)
	Defer func(context.Context, Lease, time.Duration) (DeferResult, error)
}

var (
	ErrLeaseLost           = errors.New("Account deletion lease is no longer current")
	ErrLeaseOutcomeUnknown = errors.New("Account deletion execution transaction outcome unknown")
	ErrExecutionControl    = errors.New("Account deletion execution requires original Account control")
	ErrExecutionDeadline   = errors.New("Account deletion execution deadline passed")
)
