package port

import (
	"context"
	"time"
)

// Delivery is one claimed acknowledgement of the outbox. Its Run and attempt token name the row; Epoch and Nonce
// are the hold on it.
type Delivery struct {
	RunID        int64
	AttemptToken string
	Epoch        int64
	Nonce        string

	JobID string
	Key   string
	Body  string

	// ExpiresAt is when Compute may forget the result.
	ExpiresAt time.Time
	Failures  int
}

// The end states of an acknowledgement. One that is not ended is sent again.
const (
	AckAccepted = "ACKED"
	// AckExpired closes an acknowledgement whose result Compute no longer has.
	AckExpired = "EXPIRED"
	// AckHeld needs an operator. Nothing claims it.
	AckHeld = "HELD"
)

// Acknowledgements is the outbox. Every call is its own transaction and takes no lock but the row's. A row that a
// deletion removed or another claim took is left alone and reported as not changed.
type Acknowledgements interface {
	Claim(ctx context.Context, nonce string, lease time.Duration) (delivery Delivery, found bool, err error)
	// Now is the database clock.
	Now(ctx context.Context) (time.Time, error)
	End(ctx context.Context, delivery Delivery, status, code string) (changed bool, err error)
	Retry(ctx context.Context, delivery Delivery, code string, delay time.Duration) (changed bool, err error)
}

// Reply says what Compute answered to an acknowledgement.
type Reply int

const (
	// ReplyAccepted is the acknowledgement recorded, now or by an earlier send.
	ReplyAccepted Reply = iota + 1
	// ReplyConflict is Compute having another result or another acknowledgement of the job.
	ReplyConflict
	// ReplyMissing is Compute no longer having the job or its result.
	ReplyMissing
	// ReplyNoRoute is a 404 of something that does not have the operation.
	ReplyNoRoute
	// ReplyRefused is the credential or the operation not accepted.
	ReplyRefused
	// ReplyInvalid is the request not understood.
	ReplyInvalid
	// ReplyUnavailable told nothing.
	ReplyUnavailable
)
