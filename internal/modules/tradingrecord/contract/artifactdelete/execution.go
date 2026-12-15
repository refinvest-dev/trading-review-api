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

// CopyKind names one temporary-copy namespace captured at admission.
type CopyKind string

const (
	CopyRawSlot  CopyKind = "RAW_SLOT"
	CopyArtifact CopyKind = "ARTIFACT"
	CopyRun      CopyKind = "RUN"
)

// CopyTarget identifies one captured copy. RAW_SLOT uses SessionID and Role,
// ARTIFACT uses ArtifactID and RUN uses RunID. ObjectKey is the adopted locator
// that the purge must preserve for the later RAW_OBJECTS step.
type CopyTarget struct {
	Kind       CopyKind
	ArtifactID int64
	SessionID  int64
	Role       string
	ObjectKey  string
	RunID      string
}

// CopyPlan is empty when no captured copy can be handled by the current claim.
type CopyPlan struct {
	Target        *CopyTarget
	ExecuteBefore time.Time
	Unresolved    bool
}

// CopyResult is supplied by the trusted file adapter after it verifies the
// namespace under its deletion fence. Pending keeps the request retryable.
type CopyResult uint8

const (
	CopyPending CopyResult = iota
	CopyAbsent
)

// CopyProgress reports one committed copy result or the component status.
// Recording an absence or a new checkpoint releases the current lease.
type CopyProgress struct {
	Copy       *CopyTarget
	Checkpoint CheckpointResult
}

type ProcessCopies func(context.Context, Lease) (CopyProgress, error)

// PurgeCopy removes one captured namespace under its own file fence. It may
// report CopyAbsent only after the namespace and its publishing files are gone.
type PurgeCopy func(context.Context, CopyTarget) (CopyResult, error)

// RawObjectTarget identifies the adopted original whose absence is verified.
type RawObjectTarget struct {
	ArtifactID int64
	SessionID  int64
	Role       string
	ObjectKey  string
}

// RawObjectPlan is empty when no original can be handled by the current claim.
// Unresolved reports a request whose original locator cannot prove absence.
type RawObjectPlan struct {
	Target        *RawObjectTarget
	ExecuteBefore time.Time
	Unresolved    bool
}

// RawObjectProgress reports one committed absence or the component status.
type RawObjectProgress struct {
	Object     *RawObjectTarget
	Checkpoint CheckpointResult
}

type ProcessRawObjects func(context.Context, Lease) (RawObjectProgress, error)

// PurgeRawObject confirms one original's absence in the prepared roots.
type PurgeRawObject func(context.Context, RawObjectTarget) (CopyResult, error)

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
	Claim                 func(context.Context, time.Duration) (*Lease, error)
	BeginCancellation     func(context.Context, Lease) (Lease, error)
	PlanNormalization     func(context.Context, Lease) (NormalizationPlan, error)
	FinishNormalization   func(context.Context, Lease, NormalizationReceipt) error
	VerifyComputeRuntime  func(context.Context, Lease) (CheckpointResult, error)
	PlanCopy              func(context.Context, Lease) (CopyPlan, error)
	FinishCopy            func(context.Context, Lease, CopyTarget, CopyResult) error
	BeginPrimaryPurge     func(context.Context, Lease) (Lease, error)
	BeginObjectPurge      func(context.Context, Lease) (Lease, error)
	PlanRawObject         func(context.Context, Lease) (RawObjectPlan, error)
	FinishRawObject       func(context.Context, Lease, RawObjectTarget, CopyResult) error
	VerifyRawObjects      func(context.Context, Lease) (CheckpointResult, error)
	VerifyRawKeys         func(context.Context, Lease) (CheckpointResult, error)
	Complete              func(context.Context, Lease) (bool, error)
	VerifyTemporaryCopies func(context.Context, Lease) (CheckpointResult, error)
	Defer                 func(context.Context, Lease, time.Duration) (DeferResult, error)
}

// ExecutionFailure reports the disposition after the deadline failure
// transaction committed. Terminal is true when the request became FAILED.
type ExecutionFailure struct {
	Terminal bool
	Cause    error
}

func (e *ExecutionFailure) Error() string {
	if e.Terminal {
		return "raw artifact deletion execution failed"
	}
	return "raw artifact deletion execution retry scheduled"
}

func (e *ExecutionFailure) Unwrap() error { return e.Cause }

var (
	ErrLeaseLost                   = errors.New("raw artifact deletion lease is no longer current")
	ErrExecutionControl            = errors.New("raw artifact deletion requires its original Account control")
	ErrExecutionDeadline           = errors.New("raw artifact deletion execution deadline passed")
	ErrLeaseOutcomeUnknown         = errors.New("raw artifact deletion execution transaction outcome unknown")
	ErrRawObjectStorageUnavailable = errors.New("raw artifact original storage unavailable")
	ErrCopyStorageUnavailable      = errors.New("raw artifact temporary copy storage unavailable")
	ErrNormalizationConfig         = errors.New("invalid raw artifact normalization client configuration")
	ErrNormalizationUnavailable    = errors.New("raw artifact normalization dependency unavailable")
	ErrNormalizationConflict       = errors.New("raw artifact normalization deletion identity conflict")
	ErrNormalizationProof          = errors.New("raw artifact normalization receipt does not match the current work")
)
