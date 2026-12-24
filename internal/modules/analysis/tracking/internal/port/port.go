// Package port is what following a confirmed job needs from the database and from Compute.
package port

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	track "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// The phases of a Dispatch this feature reads and writes (D13-1). PhaseSubmitted is claimed for polling and
// PhaseFailed for a due cancellation.
const (
	PhaseSubmitted = "SUBMITTED"
	// PhaseResultReady has a completed job whose result publication has not taken yet.
	PhaseResultReady = "RESULT_READY"
	// PhaseHeld cannot be judged automatically. Nothing claims it.
	PhaseHeld     = "POLL_HELD"
	PhaseObsolete = "OBSOLETE"
	PhaseFailed   = "TERMINAL_FAILURE"
)

// Claim is one Worker's hold on a Dispatch. Version is the row version its next write expects.
type Claim struct {
	RunID   int64
	Epoch   int64
	Nonce   string
	Version int64
}

// Dispatch is the stored state of a confirmed job. An empty LeaseNonce is no lease and a zero time is none.
type Dispatch struct {
	RunID         int64
	Phase         string
	ClaimEpoch    int64
	LeaseNonce    string
	LeaseUntil    time.Time
	Version       int64
	NextAttemptAt time.Time

	// The following were fixed by the create.
	JobID              string
	RetryPolicyVersion string
	MaxPayloadBytes    int64
	// SentAt is when the create was first sent.
	SentAt time.Time

	// IssuingToken is the attempt grants are issued for.
	IssuingToken string
	// GrantExpiresAt is when the last issued grant pair expires; zero when it was not stored.
	GrantExpiresAt time.Time

	// ConfirmedToken is empty until a status answer told of an attempt.
	ConfirmedToken string
	Attempt        int
	GrantRevision  int64
	RetryCutoffAt  time.Time
	// UpdateExpectedRevision is the grant revision a sent and unconfirmed grant update expected.
	UpdateExpectedRevision *int64

	PollFailures    int
	LastPolledAt    time.Time
	LastFailureCode string

	PayloadID  string
	ResultHash string
	// CancelNextAt is when a job whose Run this service closed is due to be cancelled.
	CancelNextAt time.Time
}

// Cancellation is a claimed cancel request of the job of a closed Run. Attempts counts this one.
type Cancellation struct {
	Claim
	JobID    string
	Attempts int
}

// Queue takes one due job. It waits for no parent.
type Queue interface {
	Claim(ctx context.Context, nonce string, lease time.Duration) (claim Claim, found bool, err error)
	// ClaimCancellation takes a due cancellation that has been claimed fewer than limit times and counts it.
	ClaimCancellation(ctx context.Context, nonce string, lease time.Duration, limit int) (Cancellation, bool, error)
	// FinishCancellation ends the lease of a claim that is still current. It is due again after delay when again,
	// and never again otherwise.
	FinishCancellation(ctx context.Context, claim Claim, again bool, delay time.Duration) error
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
	// LoadInputHash is the analysisInputHash of the bound input of the Run.
	LoadInputHash(ctx context.Context, runID int64) (hash string, found bool, err error)
	// SaveDispatch writes what polling changes of a Dispatch whose stored version is the previous one.
	SaveDispatch(ctx context.Context, dispatch Dispatch, at time.Time) error
	// SaveRun writes the state of a Run whose stored version is the previous one.
	SaveRun(ctx context.Context, run domain.Run) error
}

// Tx runs one transaction with the store and the Record source lock of it.
type Tx func(context.Context, func(context.Context, Store, record.LockSource) error) error

// Outcome says what one call proved.
type Outcome int

const (
	// Answered is a well formed status, which still has to be judged, the receipt of exactly the sent update, or
	// an accepted cancellation.
	Answered Outcome = iota + 1
	// Unavailable told nothing. An update may or may not have been applied.
	Unavailable
	// Refused is the credential or the route not accepted.
	Refused
	// NotFound is Compute saying it has no such job.
	NotFound
	// Conflict is a refusal of the job's state.
	Conflict

	// The following are of a grant update only. NotSent reached Compute with nothing.
	NotSent
	// Stale did not apply because the job moved on or the grants were seen as expired.
	Stale
	// Deleted is a Run that the runtime deletion already closed.
	Deleted
	// Rejected can never be accepted and is a fault of this service.
	Rejected
	// Unrestorable is an input file that cannot be made again, so nothing was sent.
	Unrestorable
)

// Reply carries the observation only when the outcome is Answered.
type Reply struct {
	Outcome     Outcome
	Observation track.Observation
}

// GrantUpdate is one send of new grants. The grants carry secret access URIs, so nothing of it is stored or
// logged besides what the Dispatch keeps of the intent.
type GrantUpdate struct {
	Mode  track.GrantMode
	Key   string
	JobID string
	// Attempt is the one the job showed; a retry starts the next.
	Attempt          int
	ExpectedRevision int64
	ExpectedToken    string
	NextToken        string

	ExpectedInputHash  string
	VersionSetHash     string
	DeletionGeneration int64
	RetryCutoffAt      time.Time
	Grants             inputgrant.Grants
}

// UpdateReply has the grant revision and attempt of an Answered update, and the public failure code of an
// Unrestorable one.
type UpdateReply struct {
	Outcome       Outcome
	GrantRevision int64
	Attempt       int
	Code          string
}

// Compute asks about a job and changes it. It never retries on its own.
type Compute interface {
	Status(ctx context.Context, jobID string) Reply
	UpdateGrants(ctx context.Context, update GrantUpdate) UpdateReply
	// Cancel asks to stop the job. The key is fixed for the Run.
	Cancel(ctx context.Context, jobID, key string) Outcome
}
