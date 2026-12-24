package application

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	track "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

// grantExpiryMargin is how long after its expiry a queued pair is replaced (D13-4).
const grantExpiryMargin = 10 * time.Second

// Why a sent or planned grant update has to be judged again. These are diagnostic state like the others.
const (
	waitingNotSent  = "GRANT_UPDATE_NOT_SENT"
	waitingStale    = "GRANT_UPDATE_STALE"
	waitingNoAnswer = "GRANT_UPDATE_UNKNOWN"
	heldDeleted     = "COMPUTE_RUN_DELETED"
)

// grantsExpired reports that the last issued grants ran out. A row from before the expiry was stored holds at
// least the grants of its create.
func (h *held) grantsExpired() bool {
	expires := h.dispatch.GrantExpiresAt
	if expires.IsZero() {
		expires = h.dispatch.SentAt.Add(inputgrant.Lifetime)
	}

	return h.now.After(expires.Add(grantExpiryMargin))
}

// plan writes the intent of one grant update (D13-5): the attempt token its grants are issued for and the revision
// it expects. The lease stays with the claim that sends it. The key and the body are not stored.
func (s *Service) plan(h *held, o track.Observation, mode track.GrantMode, inputHash string) (
	*port.GrantUpdate, error,
) {
	key, err := s.dependencies.NewUpdateKey()
	if err != nil {
		return nil, err
	}

	d := &h.dispatch
	next := o.AttemptToken
	if mode == track.StartRetryAttempt {
		// A retry that was planned and is not in the job keeps its token.
		if next = d.IssuingToken; next == o.AttemptToken {
			if next, err = s.dependencies.NewAttemptToken(); err != nil {
				return nil, err
			}
		}
	}
	d.IssuingToken = next
	revision := o.GrantRevision
	d.UpdateExpectedRevision = &revision

	return &port.GrantUpdate{
		Mode: mode, Key: key, JobID: d.JobID, Attempt: o.Attempt,
		ExpectedRevision: revision, ExpectedToken: o.AttemptToken, NextToken: next,
		ExpectedInputHash: inputHash, VersionSetHash: h.run.VersionSetHash,
		DeletionGeneration: track.LiveDeletionGeneration, RetryCutoffAt: d.RetryCutoffAt,
	}, nil
}

// renew issues new grants for a committed intent and sends them once, outside any transaction. claim is the one
// that committed the intent and work bounds the calls to its lease.
func (s *Service) renew(ctx, work context.Context, claim port.Claim, update port.GrantUpdate) (reason, err error) {
	grants, reply := s.issue(work, claim.RunID, update.NextToken)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if reply.Outcome == 0 {
		send, reason, err := s.fence(ctx, claim, grants.ExpiresAt)
		if err != nil || !send {
			return reason, err
		}
		claim.Version++

		update.Grants = grants
		reply = s.dependencies.Compute.UpdateGrants(work, update)
		// A stopping Worker leaves the intent: the next status shows whether it was applied.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	err = s.underClaim(ctx, claim, func(ctx context.Context, h *held) (bool, error) {
		reason, err = s.updated(ctx, h, update, reply)

		return true, err
	})

	return reason, err
}

// issue makes the grant pair of an intent, rebuilding lost input files first. The reply is zero when the grants
// can be sent.
func (s *Service) issue(ctx context.Context, runID int64, attemptToken string) (inputgrant.Grants, port.UpdateReply) {
	var none inputgrant.Grants
	command := inputgrant.IssueCommand{
		RunID: runID, AttemptToken: attemptToken, DeletionGeneration: track.LiveDeletionGeneration,
	}
	grants, err := s.dependencies.Issue(ctx, command)
	if errors.Is(err, inputgrant.ErrInputMissing) {
		restored, restoreErr := s.dependencies.Restore(ctx, runID)
		switch {
		case restoreErr != nil:
		case restored.State == preparation.Failed:
			return none, port.UpdateReply{Outcome: port.Unrestorable, Code: restored.Failure.Code}
		case restored.State == preparation.Bound:
			grants, err = s.dependencies.Issue(ctx, command)
		}
	}
	if err != nil {
		return none, port.UpdateReply{Outcome: port.NotSent}
	}

	return grants, port.UpdateReply{}
}

// fence stores when the issued pair expires before it is sent, since Compute may hold it from then on, and looks
// at the source once more. send is false when the job is not to be sent anything.
func (s *Service) fence(ctx context.Context, claim port.Claim, expires time.Time) (send bool, reason, err error) {
	err = s.underClaim(ctx, claim, func(_ context.Context, h *held) (bool, error) {
		send, reason = false, nil
		switch {
		case h.closed:
			h.obsolete()
		case h.broken:
			reason = contract.ErrPollHeld
			h.hold(heldBroken)
		default:
			send = true
			if expires.After(h.dispatch.GrantExpiresAt) {
				h.dispatch.GrantExpiresAt = expires
			}
		}

		return true, nil
	})

	return send && err == nil, reason, err
}

// updated stores the reply of one grant update as the response table of D13-5 says. What is not a receipt leaves
// the intent, so that the next status judges again.
func (s *Service) updated(ctx context.Context, h *held, sent port.GrantUpdate, reply port.UpdateReply) (
	reason, err error,
) {
	switch {
	case h.closed:
		h.obsolete()
		return nil, nil
	case h.broken:
		h.hold(heldBroken)
		return contract.ErrPollHeld, nil
	}

	d := &h.dispatch
	switch reply.Outcome {
	case port.Answered:
		d.Attempt, d.GrantRevision, d.ConfirmedToken = reply.Attempt, reply.GrantRevision, sent.NextToken
		d.UpdateExpectedRevision = nil
		d.PollFailures, d.LastFailureCode = 0, ""
		s.again(h)
	case port.Unrestorable:
		// The job waits for grants that cannot be made, so it is told to stop.
		if reply.Code == preparation.CodeInternal {
			reason = contract.ErrDefect
		}
		d.CancelNextAt = h.now

		return reason, h.fail(ctx, track.Ending{Code: reply.Code})
	case port.Rejected:
		d.CancelNextAt = h.now

		return contract.ErrDefect, h.fail(ctx, track.InternalFailure())
	case port.NotFound:
		h.hold(heldNotFound)
		return contract.ErrPollHeld, nil
	case port.Deleted:
		// Compute closed the Run for a deletion that this service does not have.
		h.hold(heldDeleted)
		return contract.ErrPollHeld, nil
	case port.Refused:
		s.backOff(h, waitingRefused)
		return contract.ErrAccessRefused, nil
	case port.Stale:
		s.backOff(h, waitingStale)
	case port.NotSent:
		s.backOff(h, waitingNotSent)
	default:
		s.backOff(h, waitingNoAnswer)
	}

	return nil, nil
}
