// Package port is what taking a Run to its Compute job needs from the database and from Compute.
package port

import (
	"context"
	"encoding/json"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// The phases of a Dispatch (D9-1). Only the first three are claimed.
const (
	// PhasePrepare builds and binds the input files.
	PhasePrepare = "PENDING"
	// PhaseReady has its input bound and no create that may have been sent.
	PhaseReady = "SUBMIT_READY"
	// PhaseUnknown is past the send fence without a confirmed job.
	PhaseUnknown = "CREATE_UNKNOWN"
	// PhaseHeld used up the resends of an unknown create. Nothing claims it.
	PhaseHeld      = "CREATE_HELD"
	PhaseSubmitted = "SUBMITTED"
	// PhaseObsolete stopped because the source of the Run is being deleted or no longer waits.
	PhaseObsolete = "OBSOLETE"
	PhaseFailed   = "TERMINAL_FAILURE"
)

// Claim is one Worker's hold on a Dispatch. Version is the row version its next write expects.
type Claim struct {
	RunID   int64
	Phase   string
	Epoch   int64
	Nonce   string
	Version int64
}

// Dispatch is the stored work state of a Run. An empty LeaseNonce is no lease.
type Dispatch struct {
	RunID         int64
	Phase         string
	ClaimEpoch    int64
	LeaseNonce    string
	LeaseUntil    time.Time
	Version       int64
	NextAttemptAt time.Time

	PrepareFailures int
	CreateFailures  int
	UnknownResends  int
	LastFailureCode string

	// Intent is fixed by the first intent to send and nil before it.
	Intent *Intent
	// SentAt is the send fence: nil means Compute cannot have the job.
	SentAt *time.Time
	// GrantExpiresAt is when the grant pair of the last send expires; zero when none was issued.
	GrantExpiresAt time.Time
	// Job is nil until Compute confirmed one.
	Job *Job
}

// Intent is what every send of a Run's create carries besides the pinned values of the Run.
type Intent struct {
	ComputeKey              string
	AttemptToken            string
	MaxPayloadBytes         int64
	ResultSchemaVersion     string
	ResultHashSpecification string
	RetryPolicyVersion      string
}

// Job is what Compute told about the job it has for the Run.
type Job struct {
	ID            string
	Attempt       int
	GrantRevision int64
	CreatedAt     time.Time
	// RetryCutoffAt is zero when the answer did not carry it.
	RetryCutoffAt time.Time
}

// Binding is the part of the input binding that the create carries besides the grants.
type Binding struct {
	InputIdentityJSON  []byte
	AnalysisInputHash  string
	CapabilitySnapshot []string
}

// Queue takes one due Dispatch of a phase. It waits for no parent.
type Queue interface {
	Claim(ctx context.Context, phase, nonce string, lease time.Duration) (claim Claim, found bool, err error)
	// CountHeld counts the Dispatches in PhaseHeld.
	CountHeld(ctx context.Context) (int, error)
}

// Store is bound to one transaction.
type Store interface {
	// Now is the database clock at the time of the call, not the start of the transaction.
	Now(ctx context.Context) (time.Time, error)
	// LoadRun reads without a lock; found is false when the Run is gone.
	LoadRun(ctx context.Context, runID int64) (run domain.Run, found bool, err error)
	LockRun(ctx context.Context, runID int64) (run domain.Run, found bool, err error)
	LockDispatch(ctx context.Context, runID int64) (dispatch Dispatch, found bool, err error)
	LoadBinding(ctx context.Context, runID int64) (binding Binding, found bool, err error)
	// SaveDispatch writes a Dispatch whose stored version is the previous one.
	SaveDispatch(ctx context.Context, dispatch Dispatch, at time.Time) error
	// SaveRun writes the state of a Run whose stored version is the previous one.
	SaveRun(ctx context.Context, run domain.Run) error
}

// Tx runs one transaction with the store and the Record source lock of it.
type Tx func(context.Context, func(context.Context, Store, record.LockSource) error) error

// Create is one send of a Run's create. The grants carry secret access URIs.
type Create struct {
	Intent
	RunID              int64
	LedgerRevisionID   string
	VersionSet         json.RawMessage
	VersionSetHash     string
	Config             json.RawMessage
	ConfigHash         string
	Binding            Binding
	Grants             inputgrant.Grants
	DeletionGeneration int64
}

// Outcome says what one send proved.
type Outcome int

const (
	// NotSent reached Compute with nothing.
	NotSent Outcome = iota + 1
	// Unknown may or may not have made a job.
	Unknown
	// Confirmed is a job of exactly this create.
	Confirmed
	// Capacity, Expired and Refused stored nothing: no room, grants seen as expired, or the credential or
	// route was not accepted.
	Capacity
	Expired
	Refused
	// Rejected can never be accepted; Code is the public failure code.
	Rejected
	// Deleted is a Run that the runtime deletion already closed.
	Deleted
)

// Reply carries no request or answer content.
type Reply struct {
	Outcome    Outcome
	Job        Job
	RetryAfter time.Duration
	Code       string
	// GrantExpiresAt is set by the sender when it issued grants for this send.
	GrantExpiresAt time.Time
}

// Compute sends one create. It never retries on its own.
type Compute interface {
	Create(ctx context.Context, create Create) Reply
}
