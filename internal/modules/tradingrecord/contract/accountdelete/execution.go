package accountdelete

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const (
	PhaseRequested      = "REQUESTED"
	PhaseCancellingJobs = "CANCELLING_JOBS"
	PhasePurgingPrimary = "PURGING_PRIMARY"
	PhasePurgingObjects = "PURGING_OBJECTS"
)

// Lease authorizes only its Account request. Token is opaque and must not be logged.
type Lease struct {
	RequestID       int64
	OwnerID         int64
	AccountID       int64
	Generation      int64
	Version         int64
	Phase           string
	Token           [16]byte
	ExpiresAt       time.Time
	DeadlineReached bool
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

type InternalBook struct {
	ID         int64
	Generation int64
}

type CancellationWork uint8

const (
	VerifyIndependentBook CancellationWork = iota + 1
	CancelInternalNormalization
	RemoveInternalCopy
)

// InternalNormalizationPlan describes a pending Run under the Account's own lease.
type InternalNormalizationPlan struct {
	Target        *bookdelete.NormalizationTarget
	ExecuteBefore time.Time
}

type Execution struct {
	Claim                func(context.Context, time.Duration) (*Lease, error)
	Plan                 func(ctx context.Context, lease Lease, afterBookID int64, limit int) (Plan, error)
	Defer                func(context.Context, Lease, time.Duration) (DeferResult, error)
	NextCancellationBook func(context.Context, Lease, CancellationWork) (*InternalBook, error)

	PlanInternalNormalization   func(context.Context, Lease, InternalBook) (InternalNormalizationPlan, error)
	FinishInternalNormalization func(context.Context, Lease, InternalBook, bookdelete.NormalizationTarget, bookdelete.NormalizationResult) error
	PlanAnalysisRuntime         func(context.Context, Lease) (bookdelete.AnalysisRuntimePlan, error)
	FinishAnalysisRuntime       func(context.Context, Lease, bookdelete.AnalysisRuntimeTarget, bookdelete.AnalysisRuntimeResult) error
	PlanTemporaryCopy           func(context.Context, Lease, InternalBook) (TemporaryCopyPlan, error)
	FinishTemporaryCopy         func(context.Context, Lease, InternalBook, TemporaryCopyTarget, bookdelete.CopyResult) error
	VerifyTemporaryCopies       func(context.Context, Lease) (bookdelete.TemporaryCopiesResult, error)
	VerifyComputeRuntime        func(context.Context, Lease) (bookdelete.ComputeRuntimeResult, error)
	BeginPrimaryPurge           func(context.Context, Lease) (*Lease, error)
	PurgePrimary                PrimaryPurge
	PurgeInternalBookPrimary    PurgeInternalBookPrimary
	PlanInternalRawObject       func(context.Context, Lease) (bookdelete.RawObjectPlan, error)
	FinishInternalRawObject     func(context.Context, Lease, bookdelete.RawObjectTarget, bookdelete.CopyResult) error
	VerifyInternalRawStorage    VerifyInternalRawStorage
	VerifyInternalDerived       VerifyInternalDerived
	BeginObjectPurge            BeginObjectPurge
	Complete                    Complete
}

type PrimaryPurge func(context.Context, Lease, VerifyEmptyAnalysis, bookdelete.VerifyCompletedBook) (bookdelete.PrimaryPurgeResult, error)
type PurgeInternalBookPrimary func(context.Context, Lease, VerifyEmptyAnalysis) (bookdelete.PrimaryPurgeResult, error)
type VerifyInternalRawStorage func(context.Context, Lease, VerifyEmptyAnalysis, bookdelete.VerifyCompletedBook) (bookdelete.RawStorageResult, error)
type VerifyInternalDerived func(context.Context, Lease, VerifyEmptyAnalysis, bookdelete.VerifyCompletedBook) (DerivedResult, error)
type BeginObjectPurge func(context.Context, Lease, VerifyEmptyAnalysis, bookdelete.VerifyCompletedBook) (*Lease, error)
type Complete func(context.Context, Lease, VerifyEmptyAnalysis, bookdelete.VerifyCompletedBook) (bool, error)

type DerivedResult uint8

const (
	DerivedPending DerivedResult = iota
	DerivedAlreadyRecorded
	DerivedRecorded
)

// AnalysisRuns is what the Account steps ask of Analysis while the captured Runs
// are still stored. Each call joins the caller's transaction.
type AnalysisRuns struct {
	// NextRuntime names a captured Run that Compute may hold and that this request
	// has not confirmed absent, or nil.
	NextRuntime func(context.Context, Lease) (*bookdelete.AnalysisRuntimeTarget, error)
	// RecordRuntime stores that the Run was confirmed absent at the given time.
	RecordRuntime func(context.Context, Lease, bookdelete.AnalysisRuntimeTarget, time.Time) error
	// Removable reports false while a captured Run may still have a Compute job
	// or a result.
	Removable func(context.Context, Lease) (bool, error)
	// Purge removes the captured Runs before Record removes their Revisions.
	Purge func(context.Context, Lease) error
}

// VerifyEmptyAnalysis checks the Account admission inventory under the same
// transaction and Account control as the Record purge.
type VerifyEmptyAnalysis func(context.Context, Lease) error

var (
	ErrLeaseLost           = errors.New("Account deletion lease is no longer current")
	ErrLeaseOutcomeUnknown = errors.New("Account deletion execution transaction outcome unknown")
	ErrExecutionControl    = errors.New("Account deletion execution requires original Account control")
	ErrExecutionDeadline   = errors.New("Account deletion execution deadline passed")
)
