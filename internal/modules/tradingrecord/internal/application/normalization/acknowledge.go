package normalization

import (
	"context"
	"errors"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var (
	ErrAcknowledgeInput       = errors.New("invalid Normalization acknowledgement settings")
	ErrAcknowledgeUnavailable = errors.New("normalization acknowledgement is unavailable")
)

type AcknowledgerDependencies struct {
	Store   persistence.AcknowledgementStore
	Compute compute.NormalizationAcknowledger
	Lease   time.Duration
	Now     func() time.Time
	// NewID returns a new UUID for claims.
	NewID func() (string, error)
	// Jitter returns a factor in [0,1).
	Jitter func() float64
}

// Acknowledger delivers the committed outbox. It never repeats a verification or a publication.
type Acknowledger struct{ deps AcknowledgerDependencies }

func NewAcknowledger(deps AcknowledgerDependencies) (*Acknowledger, error) {
	if deps.Store == nil || deps.Compute == nil || deps.Lease <= 0 || deps.Now == nil || deps.NewID == nil ||
		deps.Jitter == nil {
		return nil, ErrAcknowledgeInput
	}
	return &Acknowledger{deps: deps}, nil
}

// Execute delivers at most one due acknowledgement and reports whether it claimed one.
func (a *Acknowledger) Execute(ctx context.Context) (bool, error) {
	handled, err := a.deliverOne(ctx)
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			return handled, cause
		}
		return handled, ErrAcknowledgeUnavailable
	}
	return handled, nil
}

func (a *Acknowledger) deliverOne(ctx context.Context) (bool, error) {
	nonce, err := a.deps.NewID()
	if err != nil {
		return false, err
	}
	now := a.deps.Now()
	ack, found, err := a.deps.Store.Claim(ctx, nonce, now, now.Add(a.deps.Lease))
	if err != nil || !found {
		return false, err
	}

	outcome, code := a.deps.Compute.Acknowledge(ctx, compute.NormalizationAck{
		Key: ack.Key, JobID: ack.JobID, SessionID: ack.SessionID, PayloadID: ack.PayloadID,
		PayloadSHA256: ack.PayloadSHA256, ResultHash: ack.ResultHash, AttemptToken: ack.AttemptToken,
		DeletionGeneration: ack.Generation, CurrentDeletionGeneration: ack.CurrentGeneration,
		Disposition: ack.Disposition, RecordedAt: ack.CreatedAt,
	})
	if err := ctx.Err(); err != nil {
		// The lease expires and the same request is sent again.
		return true, err
	}
	return true, a.settle(ctx, ack, outcome, code)
}

func (a *Acknowledger) settle(ctx context.Context, ack persistence.Acknowledgement, outcome compute.AckOutcome,
	code string,
) error {
	now := a.deps.Now()
	var err error
	switch outcome {
	case compute.AckAccepted:
		_, err = a.deps.Store.Complete(ctx, ack, now)
	case compute.AckRefused:
		_, err = a.deps.Store.Fail(ctx, ack, code, now)
	default:
		if next, ok := a.nextDelivery(ack, now); ok {
			_, err = a.deps.Store.Retry(ctx, ack, code, next, now)
		} else {
			// The delivery was never confirmed; Compute keeps the payload until it expires on its own.
			_, err = a.deps.Store.Fail(ctx, ack, domain.ResultNotAvailable, now)
		}
	}
	return err
}

// nextDelivery stays within the policy pinned on the Run and before the payload expires.
func (a *Acknowledger) nextDelivery(ack persistence.Acknowledgement, now time.Time) (time.Time, bool) {
	policy, err := domain.ParseRetryPolicy(ack.RetryPolicyJSON)
	if err != nil {
		return time.Time{}, false
	}
	next, ok := policy.NextAttempt(ack.AttemptCount, ack.CreatedAt, now, 0, a.deps.Jitter())
	return next, ok && next.Before(ack.PayloadExpiresAt)
}
