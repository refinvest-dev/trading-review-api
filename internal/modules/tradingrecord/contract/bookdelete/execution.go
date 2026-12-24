package bookdelete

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

// Lease identifies one claim, its request version and the original Book parent.
// Token is an opaque per-claim fence. It must not be logged.
type Lease struct {
	RequestID  int64
	OwnerID    int64
	AccountID  int64
	BookID     int64
	Generation int64
	Version    int64
	Phase      string
	Token      [16]byte
	ExpiresAt  time.Time
}

// AnalysisRuns is what the deletion steps ask of Analysis about the Runs an
// admitted deletion captured. Each call joins the caller's transaction after
// Record locked its own scope.
type AnalysisRuns struct {
	// NextRuntime names a captured Run that Compute may hold and that this request
	// has not confirmed absent, or nil.
	NextRuntime func(context.Context, Lease) (*AnalysisRuntimeTarget, error)
	// RecordRuntime stores that the Run was confirmed absent at the given time.
	RecordRuntime func(context.Context, Lease, AnalysisRuntimeTarget, time.Time) error
	// Removable reports false while a captured Run may still have a Compute job,
	// or is in a state Purge cannot prove gone.
	Removable func(context.Context, Lease) (bool, error)
	// Purge removes the captured Runs and their results before Record removes their Revisions.
	Purge        func(context.Context, Lease) error
	VerifyAbsent func(context.Context, Lease) error

	// Captured and LatestRun move the latest pointer of a Book that stays. Only an ImportSession deletion
	// supplies them: a Book or Account deletion removes the pointer with its Book.
	//
	// Captured reports whether the request captured the Run, removed or not.
	Captured func(context.Context, Lease, int64) (bool, error)
	// LatestRun names the Run the pointer takes for the Book's latest Revision, or nil.
	LatestRun func(context.Context, Lease, string) (*int64, error)
}

// Execution supplies Record capabilities bound to one Workflow transaction.
type Execution struct {
	Claim                 func(context.Context, time.Duration) (*Lease, error)
	LoadCheckpoints       func(context.Context, Lease) ([]string, error)
	BeginCancellation     func(context.Context, Lease) (Lease, error)
	PlanNormalization     func(context.Context, Lease, int) (NormalizationPlan, error)
	FinishNormalization   func(context.Context, Lease, NormalizationTarget, NormalizationResult) error
	PlanAnalysisRuntime   func(context.Context, Lease) (AnalysisRuntimePlan, error)
	FinishAnalysisRuntime func(context.Context, Lease, AnalysisRuntimeTarget, AnalysisRuntimeResult) error
	PlanRunCopy           func(context.Context, Lease) (RunCopyPlan, error)
	FinishRunCopy         func(context.Context, Lease, string, CopyResult) error
	PlanSessionCopy       func(context.Context, Lease) (SessionCopyPlan, error)
	FinishSessionCopy     func(context.Context, Lease, int64, CopyResult) error
	PlanArtifactCopy      func(context.Context, Lease) (ArtifactCopyPlan, error)
	FinishArtifactCopy    func(context.Context, Lease, ArtifactCopyTarget, CopyResult) error
	PlanLegacyCopy        func(context.Context, Lease) (LegacyCopyPlan, error)
	FinishLegacyCopy      func(context.Context, Lease, LegacyCopyTarget, CopyResult) error
	VerifyTemporaryCopies func(context.Context, Lease) (TemporaryCopiesResult, error)
	VerifyComputeRuntime  func(context.Context, Lease) (ComputeRuntimeResult, error)
	BeginPrimaryPurge     func(context.Context, Lease) (*Lease, error)
	PurgePrimary          func(context.Context, Lease) (PrimaryPurgeResult, error)
	BeginObjectPurge      func(context.Context, Lease) (*Lease, error)
	PlanRawObject         func(context.Context, Lease) (RawObjectPlan, error)
	FinishRawObject       func(context.Context, Lease, RawObjectTarget, CopyResult) error
	VerifyRawStorage      func(context.Context, Lease) (RawStorageResult, error)
	Complete              func(context.Context, Lease) (bool, error)
	RecordFailure         func(context.Context, Lease, ExecutionFailureKind) (FailureDecision, error)
}

type TemporaryCopiesResult uint8

const (
	// Pending and AlreadyRecorded leave the current lease available to the caller.
	TemporaryCopiesPending TemporaryCopiesResult = iota
	TemporaryCopiesAlreadyRecorded
	// Recorded confirms that the new checkpoint and lease release committed.
	TemporaryCopiesRecorded
)

type ComputeRuntimeResult uint8

const (
	// Pending and AlreadyRecorded leave the current lease available to the caller.
	ComputeRuntimePending ComputeRuntimeResult = iota
	ComputeRuntimeAlreadyRecorded
	// Recorded confirms that the new checkpoint and lease release committed.
	ComputeRuntimeRecorded
)

type PrimaryPurgeResult uint8

const (
	PrimaryPurgeUnconfirmed PrimaryPurgeResult = iota
	// Recorded releases the lease. AlreadyRecorded leaves the current lease available.
	PrimaryPurgeRecorded
	PrimaryPurgeAlreadyRecorded
)

// NormalizationPlan contains the original deletion identity and one bounded page.
// A page describes pending work. It does not attest to absence.
type NormalizationPlan struct {
	RequestID     int64
	Generation    int64
	ExecuteBefore time.Time
	Targets       []NormalizationTarget
	HasMore       bool
}

type NormalizationTarget struct {
	RunID                    string
	SessionID                int64
	SourceDeletionGeneration int64
}

var (
	ErrLeaseLost           = errors.New("Book deletion lease is no longer current")
	ErrLeaseOutcomeUnknown = errors.New("Book deletion lease transaction outcome unknown")
	ErrPlanPhase           = errors.New("Book deletion phase does not permit this execution step")
	ErrExecutionControl    = errors.New("Book deletion execution requires resolved Account and Book control")
	ErrExecutionDeadline   = errors.New("Book deletion execution deadline passed")
)
