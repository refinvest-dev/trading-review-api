package port

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

// A held dispatch is excluded from automatic claims until an operator resolves it.
const (
	CreateOutcomeUnknown  = "CREATE_OUTCOME_UNKNOWN"
	CreateOutcomeHeld     = "CREATE_OUTCOME_HELD"
	SourceArtifactMissing = "SOURCE_ARTIFACT_MISSING"
	SourceArtifactHeld    = "SOURCE_ARTIFACT_MISSING_HELD"
)

// ClaimedDispatch is one claimed create together with the immutable Run values it is built from.
type ClaimedDispatch struct {
	DispatchID, LeaseOwner, ComputeKey        string
	AttemptCount                              int
	DispatchPin, RunPin                       normalizationrun.ResultPin
	RunID, AttemptToken                       string
	OwnerID, BookID, SessionID, Generation    int64
	InputFingerprint, InputJSON, IdentityJSON string
	InstrumentTermsJSON, DeliveryPolicyJSON   string
	RetryPolicyVersion, RetryPolicyJSON       string
	RunCreatedAt                              time.Time
}

// DispatchQueue claims one due PENDING dispatch in a single statement. No parent is locked.
// A dispatch whose result pair this Worker cannot submit is not claimed.
type DispatchQueue interface {
	// ClaimUnsent takes a dispatch whose create was never started.
	ClaimUnsent(ctx context.Context, owner string, now, until time.Time) (ClaimedDispatch, bool, error)
	// ClaimUnresolved takes a started create whose outcome was never stored and whose lease has ended.
	ClaimUnresolved(ctx context.Context, owner string, now, until time.Time) (ClaimedDispatch, bool, error)
}

type DispatchFailure struct {
	Code, UserAction string
	Retryable        bool
}

// DispatchStore stores the outcome inside one transaction. Every change requires the unexpired lease and reports
// false when another claim owns the dispatch.
type DispatchStore interface {
	// LockDispatchScope locks the parents and Session in deletion admission order and reports whether the Run is
	// still the Session's validation.
	LockDispatchScope(context.Context, ClaimedDispatch) (bool, error)
	// RawAvailable reports whether every pinned artifact can still be read.
	RawAvailable(context.Context, ClaimedDispatch, []normalizationrun.ArtifactInput, time.Time) (bool, error)
	MarkSubmitted(ctx context.Context, claim ClaimedDispatch, jobID string, now time.Time) (bool, error)
	// ScheduleRetry is only for a create that certainly did not reach Compute.
	ScheduleRetry(ctx context.Context, claim ClaimedDispatch, code string, next, now time.Time) (bool, error)
	// Hold releases the claim and keeps the create marked as started.
	Hold(ctx context.Context, claim ClaimedDispatch, code string, next, now time.Time) (bool, error)
	MarkObsolete(ctx context.Context, claim ClaimedDispatch, now time.Time) (bool, error)
	// MarkFailed ends the dispatch, Run and attempt and fails the Session.
	MarkFailed(ctx context.Context, claim ClaimedDispatch, failure DispatchFailure, now time.Time) (bool, error)
}

// DispatchPermit holds the shared transition fence while fn claims, sends and records. open is false and fn does
// not run while the transition control is paused or this instance is already sending.
type DispatchPermit interface {
	WithDispatchPermit(ctx context.Context, fn func(context.Context) error) (open bool, err error)
}
