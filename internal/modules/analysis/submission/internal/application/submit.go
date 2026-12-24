package application

import (
	"cmp"
	"context"
	"errors"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/port"
)

const (
	// The versions a create asks for. Each has one value in the contract.
	resultSchemaVersion     = "TRADING_ANALYTICS_RESULT_SCHEMA_V1"
	resultHashSpecification = "TRADING_ANALYTICS_RESULT_HASH_V1"
	retryPolicyVersion      = "ANALYTICS_RETRY_V1"
	// liveDeletionGeneration is the execution fence of a Run that no deletion blocks (ADR-105 C1).
	liveDeletionGeneration int64 = 0

	computeKeyPrefix = "trading-analysis-run-"
	codeInternal     = preparation.CodeInternal
)

// sending is one committed intent: what to send, and whether an earlier send may have made the job.
type sending struct {
	claim  port.Claim
	create port.Create
	// prior means a send before this claim has no known outcome, so nothing this claim hears proves that no
	// job exists.
	prior bool
}

// Submit sends the create of one Run. An unknown create is taken before a new one: its Run may already have a
// job.
func (s *Service) Submit(ctx context.Context) (bool, error) {
	claim, found, err := s.claim(ctx, port.PhaseUnknown, s.settings.SubmitLease)
	if err != nil {
		return false, err
	}
	if !found {
		if claim, found, err = s.claim(ctx, port.PhaseReady, s.settings.SubmitLease); err != nil || !found {
			return false, err
		}
	}

	intent, reason, err := s.intend(ctx, claim)
	if err != nil || intent == nil {
		return true, report(ctx, reason, err)
	}

	work, cancel := context.WithTimeout(ctx, workDeadline(s.settings.SubmitLease))
	defer cancel()
	reply := s.send(work, *intent)
	// A stopping Worker leaves the intent as it is: the next claim resends under the same identity.
	if err := ctx.Err(); err != nil {
		return true, err
	}

	err = s.underClaim(ctx, intent.claim, func(ctx context.Context, h *held) error {
		reason, err = s.answered(ctx, h, *intent, reply)

		return err
	})

	return true, report(ctx, reason, err)
}

// report returns the reason a person is needed only for something that was stored.
func report(ctx context.Context, reason, err error) error {
	if err == nil && reason != nil {
		return reason
	}

	return outcome(ctx, err)
}

// intend commits the intent to send and the send fence (D9-3), or ends the Run or its Dispatch instead. It
// returns nil when nothing is to be sent, and the reason a person is needed, if any.
func (s *Service) intend(ctx context.Context, claim port.Claim) (intent *sending, reason error, err error) {
	err = s.underClaim(ctx, claim, func(ctx context.Context, h *held) error {
		intent, reason = nil, nil
		prior := claim.Phase == port.PhaseUnknown
		if h.closed {
			h.obsolete()
			return nil
		}

		binding, bound, err := h.store.LoadBinding(ctx, h.run.ID)
		if err != nil {
			return err
		}
		if !prior {
			switch {
			case h.broken || !bound:
				reason = contract.ErrDefect
				return h.fail(ctx, codeInternal, false)
			case h.expired():
				return h.fail(ctx, preparation.CodeTemporaryDependency, true)
			}
		} else {
			// A Run that may have a job is never failed for what this service found wrong afterwards.
			if h.broken || !bound || h.dispatch.UnknownResends >= maxUnknownResends {
				reason = contract.ErrCreateHeld
				h.release(port.PhaseHeld)

				return nil
			}
			h.dispatch.UnknownResends++
		}

		if h.dispatch.Intent == nil {
			token, err := s.dependencies.NewAttemptToken()
			if err != nil {
				return err
			}
			h.dispatch.Intent = &port.Intent{
				ComputeKey:              computeKeyPrefix + strconv.FormatInt(h.run.ID, 10),
				AttemptToken:            token,
				MaxPayloadBytes:         s.settings.MaxPayloadBytes,
				ResultSchemaVersion:     resultSchemaVersion,
				ResultHashSpecification: resultHashSpecification,
				RetryPolicyVersion:      retryPolicyVersion,
			}
		}
		if h.dispatch.SentAt == nil {
			sentAt := h.now
			h.dispatch.SentAt = &sentAt
		}
		// The lease stays: from this commit on, a claim that finds the Run assumes the create was sent.
		h.dispatch.Phase = port.PhaseUnknown
		if h.run.ProgressStage != domain.StageDispatching {
			h.run = h.run.Dispatching(h.now)
			if err := h.store.SaveRun(ctx, h.run); err != nil {
				return err
			}
		}

		sent := claim
		sent.Phase, sent.Version = port.PhaseUnknown, claim.Version+1
		intent = &sending{claim: sent, prior: prior, create: port.Create{
			Intent: *h.dispatch.Intent, RunID: h.run.ID, LedgerRevisionID: h.run.RevisionID,
			VersionSet: h.run.VersionSet, VersionSetHash: h.run.VersionSetHash,
			Config: h.run.Config, ConfigHash: h.run.ConfigHash,
			Binding: binding, DeletionGeneration: liveDeletionGeneration,
		}}

		return nil
	})
	if err != nil {
		intent = nil
	}

	return intent, reason, err
}

// send issues new grants and sends the create with them. Earlier grants stay usable: an earlier send may have
// made the job that holds them.
func (s *Service) send(ctx context.Context, intent sending) port.Reply {
	command := inputgrant.IssueCommand{
		RunID: intent.create.RunID, AttemptToken: intent.create.AttemptToken,
		DeletionGeneration: intent.create.DeletionGeneration,
	}
	grants, err := s.dependencies.Issue(ctx, command)
	if errors.Is(err, inputgrant.ErrInputMissing) {
		restored, restoreErr := s.dependencies.Restore(ctx, command.RunID)
		switch {
		case restoreErr != nil:
		case restored.State == preparation.Failed:
			// The same bytes cannot be made again.
			return port.Reply{Outcome: port.Rejected, Code: restored.Failure.Code}
		case restored.State == preparation.Bound:
			grants, err = s.dependencies.Issue(ctx, command)
		}
	}
	if err != nil {
		return port.Reply{Outcome: port.NotSent}
	}

	create := intent.create
	create.Grants = grants
	reply := s.dependencies.Compute.Create(ctx, create)
	// Compute may hold these grants whatever it answered, so polling waits for them to run out (D13-4).
	reply.GrantExpiresAt = grants.ExpiresAt

	return reply
}

// answered stores the reply of one send as the response table of D9-3 says. reason names why a person is
// needed, if one is.
func (s *Service) answered(ctx context.Context, h *held, intent sending, reply port.Reply) (reason, err error) {
	d := &h.dispatch
	if reply.GrantExpiresAt.After(d.GrantExpiresAt) {
		d.GrantExpiresAt = reply.GrantExpiresAt
	}
	// Only a reply that stored nothing, with no earlier send of unknown outcome, proves that there is no job.
	noJob := !intent.prior && reply.Outcome != port.Unknown && reply.Outcome != port.Confirmed

	switch {
	case reply.Outcome == port.Confirmed:
		job := reply.Job
		d.Job = &job
		d.LastFailureCode = ""
		if h.closed {
			// The job is kept so that the deletion can stop it (D9-7).
			h.obsolete()
			return nil, nil
		}
		h.run = h.run.Started(h.now)
		h.release(port.PhaseSubmitted)
		d.NextAttemptAt = h.now

		return nil, h.store.SaveRun(ctx, h.run)

	case h.closed || reply.Outcome == port.Deleted:
		if noJob {
			d.SentAt = nil
		}
		h.obsolete()

		return nil, nil

	case reply.Outcome == port.Rejected && noJob:
		d.SentAt = nil
		if reply.Code == codeInternal {
			reason = contract.ErrDefect
		}

		return reason, h.fail(ctx, reply.Code, false)

	case noJob:
		d.SentAt = nil
		d.LastFailureCode = lastFailure(reply.Outcome)
		if reply.Outcome == port.Refused {
			reason = contract.ErrAccessRefused
		}
		if h.expired() {
			return reason, h.fail(ctx, preparation.CodeTemporaryDependency, true)
		}
		h.wait(max(min(reply.RetryAfter, maxRetryAfter), s.backoff(d.CreateFailures, maxStageDelay)))
		d.CreateFailures++
		h.release(port.PhaseReady)

		return reason, nil

	case reply.Outcome == port.Refused || reply.Outcome == port.NotSent:
		// Nothing about the earlier send was asked, so the resend does not count against the unknown budget.
		d.UnknownResends--
		d.LastFailureCode = lastFailure(reply.Outcome)
		d.NextAttemptAt = h.now.Add(s.backoff(d.CreateFailures, maxStageDelay))
		d.CreateFailures++
		h.release(port.PhaseUnknown)
		if reply.Outcome == port.Refused {
			reason = contract.ErrAccessRefused
		}

		return reason, nil

	default:
		// The outcome stays unknown. The deadline alone never fails such a Run.
		d.LastFailureCode = cmp.Or(reply.Code, lastFailure(reply.Outcome))
		if d.UnknownResends >= maxUnknownResends {
			h.release(port.PhaseHeld)
			return contract.ErrCreateHeld, nil
		}
		floor := min(reply.RetryAfter, maxRetryAfter)
		d.NextAttemptAt = h.now.Add(max(floor, s.backoff(d.UnknownResends, maxUnknownDelay)))
		h.release(port.PhaseUnknown)

		return nil, nil
	}
}

// lastFailure names why a Dispatch waits. It is diagnostic state, not a public failure code.
func lastFailure(of port.Outcome) string {
	switch of {
	case port.NotSent:
		return "CREATE_NOT_SENT"
	case port.Capacity:
		return "COMPUTE_CAPACITY_EXCEEDED"
	case port.Expired:
		return "INPUT_GRANT_EXPIRED"
	case port.Refused:
		return "COMPUTE_ACCESS_REFUSED"
	default:
		return "CREATE_OUTCOME_UNKNOWN"
	}
}
