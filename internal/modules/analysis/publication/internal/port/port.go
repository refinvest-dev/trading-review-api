// Package port is what receiving, publishing and acknowledging a result needs from the database, the disk, Compute
// and the Record module.
package port

import (
	"context"
	"io"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
)

// The phases of a Dispatch this feature reads and writes. Only PhaseResultReady is claimed.
const (
	PhaseResultReady = "RESULT_READY"
	PhasePublished   = "PUBLISHED"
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

// Dispatch is the stored state of a completed job. An empty LeaseNonce is no lease and a zero time is none.
type Dispatch struct {
	RunID         int64
	Phase         string
	ClaimEpoch    int64
	LeaseNonce    string
	LeaseUntil    time.Time
	Version       int64
	NextAttemptAt time.Time

	// The following were fixed by the create and by the status answer that completed the job.
	JobID           string
	MaxPayloadBytes int64
	AttemptToken    string
	PayloadID       string
	ResultHash      string

	Failures        int
	LastFailureCode string
	// TransferMismatched records a complete download that was not the payload its descriptor names.
	TransferMismatched bool
	// ExpiresAt is when Compute may drop the payload. It is zero until a descriptor was accepted.
	ExpiresAt time.Time
}

// Stage is the header of a stored result.
type Stage struct {
	RunID      int64
	ResultID   int64
	ClaimEpoch int64

	PayloadID          string
	ByteSize           int64
	PayloadSHA256      string
	ResultHash         string
	EvidenceHash       string
	CountsJSON         string
	SectionDigestsJSON string

	ResultSchemaVersion     string
	ResultHashSpecification string
}

// Queue takes one due result. It waits for no parent.
type Queue interface {
	// Claim takes a result that is still to be received.
	Claim(ctx context.Context, nonce string, lease time.Duration) (claim Claim, found bool, err error)
	// ClaimSealed takes a result whose stage is sealed and not yet published.
	ClaimSealed(ctx context.Context, nonce string, lease time.Duration) (claim Claim, found bool, err error)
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
	// SaveDispatch writes what receiving changes of a Dispatch whose stored version is the previous one.
	SaveDispatch(ctx context.Context, dispatch Dispatch, at time.Time) error
	// SaveRun writes the state of a Run whose stored version is the previous one.
	SaveRun(ctx context.Context, run domain.Run) error

	// DropStage removes what an earlier claim stored of a result and did not seal.
	DropStage(ctx context.Context, runID int64) error
	AddStage(ctx context.Context, stage Stage, at time.Time) error
	AddChunks(ctx context.Context, runID int64, first int, chunks [][]byte) error
	AddMetric(ctx context.Context, runID int64, metric result.MetricProjection) error
	AddMemberships(ctx context.Context, runID int64, memberships []result.Membership) error
	AddUnits(ctx context.Context, runID int64, units []result.Unit) error
	// AddPairs stores pairs that follow each other in the result. first is the place of the first one.
	AddPairs(ctx context.Context, runID int64, first int, pairs []string) error
	// SealStage marks the stage of the claim complete. It fails when there is no such stage.
	SealStage(ctx context.Context, runID, claimEpoch int64) error
	// LoadSealed returns the header of a sealed stage.
	LoadSealed(ctx context.Context, runID int64) (stage Stage, found bool, err error)
	// PublishStage makes the sealed stage of the claim the result of its Run. It copies nothing and fails when
	// there is no such stage.
	PublishStage(ctx context.Context, runID, claimEpoch int64, at time.Time) error
	// AddAcknowledgement queues what Compute is told about the result, due at once.
	AddAcknowledgement(ctx context.Context, ack result.Acknowledgement, at time.Time) error
}

// Record is the Record side of one transaction. Latest needs the locks of Lock.
type Record struct {
	Lock   record.LockSource
	Latest record.LatestAnalysis
}

// Tx runs one transaction with the store and the Record capabilities of it.
type Tx func(context.Context, func(context.Context, Store, Record) error) error

// Outcome says what one call to Compute proved.
type Outcome int

const (
	// Received is a descriptor, which still has to be judged, or a payload that is the one asked for.
	Received Outcome = iota + 1
	// Unavailable told nothing, or that the payload cannot be read now.
	Unavailable
	// Refused is the credential or the route not accepted.
	Refused
	// Expired is Compute saying that it dropped the payload.
	Expired
	// Unknown is Compute saying it has no such job, or no result of it.
	Unknown
	// Malformed is an answer of the right job that is not a descriptor.
	Malformed
	// Mismatched is a complete payload with another length or hash than asked for. Code names which.
	Mismatched
	// Rejected is a payload that cannot be received. Code names why.
	Rejected
)

// Lookup carries the descriptor only when the outcome is Received.
type Lookup struct {
	Outcome    Outcome
	Descriptor result.Descriptor
}

type Download struct {
	PayloadID string
	Size      int64
	SHA256    string
	// Maximum is the cap the create negotiated.
	Maximum int64
}

type Transfer struct {
	Outcome Outcome
	Code    string
}

// Compute asks for the result of a job. It never retries on its own.
type Compute interface {
	Descriptor(ctx context.Context, jobID string) Lookup
	// Payload writes the bytes to sink while it counts and hashes them.
	Payload(ctx context.Context, download Download, sink io.Writer) Transfer
	// Acknowledge sends the stored body under the stored key.
	Acknowledge(ctx context.Context, delivery Delivery) Reply
}

// Spools hold a downloaded payload until it is verified and staged.
type Spools = revisionfiles.CreateSpool
