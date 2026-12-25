package application

import (
	"context"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

// Why an acknowledgement waits or ended. These are diagnostic state.
const (
	ackUnavailable = "ACK_UNAVAILABLE"
	ackRejected    = "ACK_REJECTED"
	ackConflict    = "ACK_CONFLICT"
	ackMissing     = "ACK_RESOURCE_MISSING"
	ackExpired     = "ACK_RESOURCE_EXPIRED"
)

// Acknowledge delivers one due acknowledgement (D14-6). It never looks at the Run: what is sent was fixed by the
// transaction that published or discarded the result, and how it ends changes no result.
func (s *Service) Acknowledge(ctx context.Context) (bool, error) {
	nonce, err := s.dependencies.NewNonce()
	if err != nil {
		return false, contract.ErrUnavailable
	}
	delivery, found, err := s.dependencies.Outbox.Claim(ctx, nonce, s.settings.ShortLease)
	if err != nil {
		return false, unavailable(ctx)
	}
	if !found {
		return false, nil
	}

	reply := s.dependencies.Compute.Acknowledge(ctx, delivery)
	// A stopping Worker leaves the claim; its lease ends and the same bytes are sent again.
	if err := ctx.Err(); err != nil {
		return true, err
	}
	reason, err := s.conclude(ctx, delivery, reply)
	if err != nil {
		return true, unavailable(ctx)
	}

	return true, reason
}

// conclude stores what a reply means. It reports a reason only for a row it changed: a deletion may have removed
// the acknowledgement of a Run whose job Compute no longer has.
func (s *Service) conclude(ctx context.Context, delivery port.Delivery, reply port.Reply) (reason, err error) {
	status, code := "", ackUnavailable
	switch reply {
	case port.ReplyAccepted:
		status, code = port.AckAccepted, ""
	case port.ReplyConflict:
		status, code, reason = port.AckHeld, ackConflict, contract.ErrAcknowledgement
	case port.ReplyMissing, port.ReplyNoRoute:
		now, err := s.dependencies.Outbox.Now(ctx)
		if err != nil {
			return nil, err
		}
		switch {
		case !now.Before(delivery.ExpiresAt):
			status, code = port.AckExpired, ackExpired
		case reply == port.ReplyMissing:
			status, code, reason = port.AckHeld, ackMissing, contract.ErrAcknowledgement
		default:
			code, reason = waitingRefused, contract.ErrAccessRefused
		}
	case port.ReplyRefused:
		code, reason = waitingRefused, contract.ErrAccessRefused
	case port.ReplyInvalid:
		code, reason = ackRejected, contract.ErrAcknowledgement
	}

	var changed bool
	if status == "" {
		changed, err = s.dependencies.Outbox.Retry(ctx, delivery, code, s.delay(delivery.Failures))
	} else {
		changed, err = s.dependencies.Outbox.End(ctx, delivery, status, code)
	}
	if err != nil || !changed {
		return nil, err
	}

	return reason, nil
}
