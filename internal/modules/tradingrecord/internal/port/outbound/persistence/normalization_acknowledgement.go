package persistence

import (
	"context"
	"time"
)

// Acknowledgement is one claimed outbox row. CurrentGeneration is set only for a discarded payload.
type Acknowledgement struct {
	Key, LeaseOwner                 string
	SessionID                       int64
	JobID, PayloadID, PayloadSHA256 string
	ResultHash, AttemptToken        string
	Generation, CurrentGeneration   int64
	Disposition, RetryPolicyJSON    string
	PayloadExpiresAt, CreatedAt     time.Time
	AttemptCount                    int
}

// AcknowledgementStore delivers the outbox. Every change requires the unexpired lease of its claim.
type AcknowledgementStore interface {
	// Claim takes one due row. No parent is locked: the row outlives the Session it came from.
	Claim(ctx context.Context, owner string, now, until time.Time) (Acknowledgement, bool, error)
	Complete(ctx context.Context, ack Acknowledgement, now time.Time) (bool, error)
	Retry(ctx context.Context, ack Acknowledgement, code string, next, now time.Time) (bool, error)
	Fail(ctx context.Context, ack Acknowledgement, code string, now time.Time) (bool, error)
}
