package artifactdelete

import (
	"context"
	"errors"
	"time"
)

const (
	PhaseRequested      = "REQUESTED"
	PhaseCancellingJobs = "CANCELLING_JOBS"
	PhasePurgingPrimary = "PURGING_PRIMARY"
	PhasePurgingObjects = "PURGING_OBJECTS"
)

// Lease identifies one committed Raw-only claim. Its opaque token is not log data.
type Lease struct {
	RequestID  int64
	OwnerID    int64
	AccountID  int64
	ArtifactID int64
	Generation int64
	Version    int64
	Phase      string
	Token      [16]byte
	ExpiresAt  time.Time
}

type NormalizationTarget struct {
	RequestID        int64
	Generation       int64
	RunID            string
	SessionID        int64
	SourceGeneration int64
}

type NormalizationPlan struct {
	Target        *NormalizationTarget
	ExecuteBefore time.Time
	Unresolved    bool
}

// NormalizationReceipt is supplied by the trusted Compute adapter after it
// verifies the response identifies the request and the immutable Run input.
type NormalizationReceipt struct {
	Target           NormalizationTarget
	VerifiedAbsentAt time.Time
	RetryAfter       time.Duration
}

// NormalizationProgress reports a committed Run receipt or the component status.
// Recording a receipt or a new checkpoint releases the current lease.
type NormalizationProgress struct {
	Receipt    *NormalizationReceipt
	Checkpoint CheckpointResult
}

type ProcessNormalization func(context.Context, Lease) (NormalizationProgress, error)

type CheckpointResult uint8

const (
	CheckpointPending CheckpointResult = iota
	CheckpointAlreadyRecorded
	CheckpointRecorded // The checkpoint and lease release committed together.
)

type DeferResult struct {
	NextAttemptAt *time.Time
	Failed        bool
}

type Execution struct {
	Claim                func(context.Context, time.Duration) (*Lease, error)
	BeginCancellation    func(context.Context, Lease) (Lease, error)
	PlanNormalization    func(context.Context, Lease) (NormalizationPlan, error)
	FinishNormalization  func(context.Context, Lease, NormalizationReceipt) error
	VerifyComputeRuntime func(context.Context, Lease) (CheckpointResult, error)
	Defer                func(context.Context, Lease, time.Duration) (DeferResult, error)
}

var (
	ErrLeaseLost                = errors.New("raw artifact deletion lease is no longer current")
	ErrExecutionControl         = errors.New("raw artifact deletion requires its original Account control")
	ErrExecutionDeadline        = errors.New("raw artifact deletion execution deadline passed")
	ErrLeaseOutcomeUnknown      = errors.New("raw artifact deletion execution transaction outcome unknown")
	ErrNormalizationConfig      = errors.New("invalid raw artifact normalization client configuration")
	ErrNormalizationUnavailable = errors.New("raw artifact normalization dependency unavailable")
	ErrNormalizationConflict    = errors.New("raw artifact normalization deletion identity conflict")
	ErrNormalizationProof       = errors.New("raw artifact normalization receipt does not match the current work")
)
