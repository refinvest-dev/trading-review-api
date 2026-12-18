package persistence

import (
	"context"
	"encoding/json"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
)

// ClaimedResult is one claimed RESULT_READY dispatch. AttemptCount counts result claims.
type ClaimedResult struct {
	ClaimedDispatch
	JobID           string
	LastFailureCode string
}

// ResultQueue claims one due V1 result that is not verified yet. No parent is locked.
type ResultQueue interface {
	ClaimResultReady(ctx context.Context, owner string, now, until time.Time) (ClaimedResult, bool, error)
}

// StageHeader is the descriptor a stage is bound to.
type StageHeader struct {
	PayloadID, JobID, AttemptToken               string
	DeletionGeneration, ByteSize                 int64
	TransportSHA256, ResultHash, ManifestHash    string
	ExpiresAt                                    time.Time
	DeliveryPolicyVersion, ContentEncoding       string
	ResultSchemaVersion, ResultHashSpecification string
	Counts, SectionDigests                       json.RawMessage
}

// Stored is a Run's stage. Base is empty until every row was received.
type Stored struct {
	Header StageHeader
	Base   string
}

// StageReader reads the stage of one Run outside any transaction.
type StageReader interface {
	Load(ctx context.Context, runID string) (Stored, bool, error)
	Stage(ctx context.Context, runID string) normalization.Stage
	InvalidEvidence(ctx context.Context, runID string, artifacts []normalization.ArtifactInput) (bool, error)
}

// ResultStore stores a receipt step inside one transaction. Writes to the stage require HoldLease first.
type ResultStore interface {
	LockDispatchScope(context.Context, ClaimedDispatch) (bool, error)
	// HoldLease locks the dispatch and reports whether this claim still owns it.
	HoldLease(ctx context.Context, claim ClaimedDispatch, now time.Time) (bool, error)
	// BeginStage creates the stage or confirms it is bound to the same descriptor.
	BeginStage(ctx context.Context, runID string, header StageHeader, now time.Time) error
	StageItems(ctx context.Context, runID string, items []normalization.StagedItem) error
	SaveStageBase(ctx context.Context, runID, base string) error
	DiscardStage(ctx context.Context, runID string) error
	// KeepValidated marks the stage verified and releases the claim. Publication takes over from there.
	KeepValidated(ctx context.Context, claim ClaimedDispatch, now time.Time) (bool, error)
	RetryResult(ctx context.Context, claim ClaimedDispatch, code string, next, now time.Time) (bool, error)
	// RememberFailure records a code under the held lease, so a later claim sees it.
	RememberFailure(ctx context.Context, claim ClaimedDispatch, code string, now time.Time) (bool, error)
	MarkObsolete(ctx context.Context, claim ClaimedDispatch, now time.Time) (bool, error)
	MarkFailed(ctx context.Context, claim ClaimedDispatch, failure DispatchFailure, now time.Time) (bool, error)
}
