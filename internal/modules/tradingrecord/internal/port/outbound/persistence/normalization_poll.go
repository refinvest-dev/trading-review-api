package persistence

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
)

// ClaimedPoll is one claimed SUBMITTED dispatch together with the current Run values.
type ClaimedPoll struct {
	ClaimedDispatch
	JobID, LogicalKey string
	// PreviousAttemptToken is the token of the attempt before the current one, empty for the first.
	PreviousAttemptToken             string
	CurrentAttempt, PollFailureCount int
}

// PollQueue claims one due SUBMITTED dispatch in a single statement. No parent is locked.
type PollQueue interface {
	ClaimSubmitted(ctx context.Context, owner string, now, until time.Time) (ClaimedPoll, bool, error)
}

// JobRetry replaces a failed Compute job with a new dispatch of the same Run.
type JobRetry struct {
	DispatchID, ComputeKey, AttemptToken, Code string
	NextAttemptAt                              time.Time
}

// PollStore stores a poll outcome inside one transaction. Every change requires the unexpired lease and reports
// false when another claim owns the dispatch.
type PollStore interface {
	LockDispatchScope(context.Context, ClaimedDispatch) (bool, error)
	RawAvailable(context.Context, ClaimedDispatch, []normalization.ArtifactInput, time.Time) (bool, error)
	// KeepPolling releases the claim after a successful poll and clears the failure count.
	KeepPolling(ctx context.Context, claim ClaimedPoll, next, now time.Time) (bool, error)
	RecordPollFailure(ctx context.Context, claim ClaimedPoll, code string, next, now time.Time) (bool, error)
	MarkResultReady(ctx context.Context, claim ClaimedPoll, now time.Time) (bool, error)
	// AdvanceAttempt stores the next attempt token before it is offered to Compute. The claim is kept.
	AdvanceAttempt(ctx context.Context, claim ClaimedPoll, token string, now time.Time) (bool, error)
	RetryJob(ctx context.Context, claim ClaimedPoll, retry JobRetry, now time.Time) (bool, error)
	// MarkRejected ends the Run, rejects the Session and restarts the retention of its raw files.
	MarkRejected(ctx context.Context, claim ClaimedDispatch, code string, now time.Time) (bool, error)
	MarkObsolete(ctx context.Context, claim ClaimedDispatch, now time.Time) (bool, error)
	MarkFailed(ctx context.Context, claim ClaimedDispatch, failure DispatchFailure, now time.Time) (bool, error)
}
