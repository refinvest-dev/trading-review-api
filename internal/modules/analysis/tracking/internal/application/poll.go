package application

import (
	"context"
	"time"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	track "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

// The backoff of a call without a usable answer (D13-2). It has no limit of attempts: an outage of Compute alone
// never fails a Run.
const (
	firstFailureDelay = 5 * time.Second
	maxFailureDelay   = 5 * time.Minute
	// The wait before the next attempt of a failed one is 1s, then 2s (ANALYTICS_RETRY_V1).
	firstRetryDelay = time.Second
	maxJitter       = 250 * time.Millisecond
)

// Why a Dispatch waits or stopped. These are diagnostic state, not public failure codes.
const (
	waitingUnavailable = "STATUS_UNAVAILABLE"
	waitingRefused     = "COMPUTE_ACCESS_REFUSED"
	waitingRetry       = "RETRY_BACKOFF"
	heldNotFound       = "JOB_NOT_FOUND"
	heldConflict       = "JOB_STATE_CONFLICT"
	heldBroken         = "STORED_STATE_MISMATCH"
)

// Poll asks Compute about one due job, stores what follows from the answer and sends the grant update the job
// asks for.
func (s *Service) Poll(ctx context.Context) (bool, error) {
	claim, found, err := s.claim(ctx)
	if err != nil || !found {
		return false, err
	}

	jobID, reason, err := s.confirm(ctx, claim)
	if err != nil || jobID == "" {
		return true, report(ctx, reason, err)
	}

	// The rest of the lease is for storing what the call found (D9-4).
	work, cancel := context.WithTimeout(ctx, s.settings.Lease-s.settings.Lease/10)
	defer cancel()
	reply := s.dependencies.Compute.Status(work, jobID)
	// A stopping Worker leaves the claim; its lease ends and the job is polled again.
	if err := ctx.Err(); err != nil {
		return true, err
	}

	var update *port.GrantUpdate
	err = s.underClaim(ctx, claim, func(ctx context.Context, h *held) (bool, error) {
		update, reason, err = s.reflect(ctx, h, reply)

		return true, err
	})
	if err == nil && update != nil {
		// The intent is committed, which raised the row version the claim writes next.
		claim.Version++
		reason, err = s.renew(ctx, work, claim, *update)
	}

	return true, report(ctx, reason, err)
}

func (s *Service) claim(ctx context.Context) (port.Claim, bool, error) {
	nonce, err := s.dependencies.NewNonce()
	if err != nil {
		return port.Claim{}, false, contract.ErrUnavailable
	}
	claim, found, err := s.dependencies.Queue.Claim(ctx, nonce, s.settings.Lease)
	if err != nil {
		return port.Claim{}, false, unavailable(ctx)
	}

	return claim, found, nil
}

// confirm checks under the locks that the claimed job is still worth asking about. It returns an empty jobID when
// it is not, after storing why.
func (s *Service) confirm(ctx context.Context, claim port.Claim) (jobID string, reason error, err error) {
	err = s.underClaim(ctx, claim, func(_ context.Context, h *held) (bool, error) {
		jobID, reason = "", nil
		switch {
		case h.closed:
			h.obsolete()
		case h.broken || h.dispatch.JobID == "" || h.dispatch.IssuingToken == "":
			reason = contract.ErrPollHeld
			h.hold(heldBroken)
		default:
			jobID = h.dispatch.JobID

			return false, nil
		}

		return true, nil
	})
	if err != nil {
		jobID = ""
	}

	return jobID, reason, err
}

// report returns the reason a person is needed only for something that was stored.
func report(ctx context.Context, reason, err error) error {
	if err == nil && reason != nil {
		return reason
	}

	return outcome(ctx, err)
}

// reflect turns one reply into the next state of the Dispatch and the Run (D13-4, D13-6 and D13-7). reason names
// why a person is needed, if one is. update is set when the lease stays to send one.
func (s *Service) reflect(ctx context.Context, h *held, reply port.Reply) (
	update *port.GrantUpdate, reason, err error,
) {
	switch {
	case h.closed:
		// The job ID is kept so that the deletion can stop the job (D13-9).
		h.obsolete()
		return nil, nil, nil
	case h.broken:
		h.hold(heldBroken)
		return nil, contract.ErrPollHeld, nil
	}

	switch reply.Outcome {
	case port.Answered:
		return s.observed(ctx, h, reply.Observation)
	case port.NotFound:
		// The result cannot be known, and a create under the same key could make a second job.
		h.hold(heldNotFound)
		return nil, contract.ErrPollHeld, nil
	case port.Conflict:
		h.hold(heldConflict)
		return nil, contract.ErrPollHeld, nil
	case port.Refused:
		s.backOff(h, waitingRefused)
		return nil, contract.ErrAccessRefused, nil
	default:
		s.backOff(h, waitingUnavailable)
		return nil, nil, nil
	}
}

// observed judges a status answer against what is stored and follows it.
func (s *Service) observed(ctx context.Context, h *held, o track.Observation) (
	update *port.GrantUpdate, reason, err error,
) {
	inputHash, bound, err := h.store.LoadInputHash(ctx, h.run.ID)
	if err != nil {
		return nil, nil, err
	}
	if !bound {
		h.hold(heldBroken)
		return nil, contract.ErrPollHeld, nil
	}

	d := &h.dispatch
	switch stored(h.run, *d, inputHash).Judge(o) {
	case track.Late:
		// Nothing of it is stored.
		s.again(h)
		return nil, nil, nil
	case track.Mismatch:
		d.PollFailures, d.LastPolledAt = 0, h.now
		// A job that has not ended would keep running for a Run that is closed. The cancellation is its own
		// step with its own due time (D13-7).
		if !o.Status.Terminal() {
			d.CancelNextAt = h.now
		}

		return nil, contract.ErrDefect, h.fail(ctx, track.InternalFailure())
	}

	waited := d.LastFailureCode
	d.LastPolledAt, d.LastFailureCode = h.now, ""
	d.Attempt, d.GrantRevision, d.ConfirmedToken = o.Attempt, o.GrantRevision, o.AttemptToken
	if d.RetryCutoffAt.IsZero() {
		d.RetryCutoffAt = o.RetryCutoffAt.Truncate(time.Microsecond)
	}
	// A sent update is settled once the job shows it, or once it no longer waits for one.
	if d.UpdateExpectedRevision != nil && (o.GrantRevision > *d.UpdateExpectedRevision || o.Status != track.Pending) {
		d.UpdateExpectedRevision = nil
	}
	unconfirmed := d.UpdateExpectedRevision != nil
	// Failures keep counting while a sent update is not in the job, so that its resends slow down.
	if !unconfirmed {
		d.PollFailures = 0
	}

	switch o.Status {
	case track.Pending, track.Running:
		mode := track.NextGrant(o, unconfirmed, h.grantsExpired())
		switch {
		case mode == "":
			s.again(h)
		case mode == track.StartRetryAttempt && !unconfirmed && waited != waitingRetry:
			// The failed attempt is left alone for its backoff before the next one starts.
			d.LastFailureCode = waitingRetry
			d.NextAttemptAt = h.now.Add(s.delay(firstRetryDelay, o.Attempt-1))
			h.release(port.PhaseSubmitted)
		default:
			update, err = s.plan(h, o, mode, inputHash)
		}

		return update, nil, err
	case track.Completed:
		d.PayloadID, d.ResultHash = o.PayloadID, o.ResultHash
		d.NextAttemptAt = h.now
		h.release(port.PhaseResultReady)
		if h.run.ProgressStage == domain.StagePersistingResult {
			return nil, nil, nil
		}
		h.run = h.run.ResultReady(h.now)

		return nil, nil, h.store.SaveRun(ctx, h.run)
	default:
		ending := track.Conclude(o)
		if ending.Defect {
			reason = contract.ErrDefect
		}

		return nil, reason, h.fail(ctx, ending)
	}
}

func stored(run domain.Run, d port.Dispatch, inputHash string) track.Stored {
	confirmed := d.ConfirmedToken
	if confirmed == "" {
		confirmed = d.IssuingToken
	}

	return track.Stored{
		RunID: run.ID, JobID: d.JobID, ExpectedInputHash: inputHash, ConfigHash: run.ConfigHash,
		VersionSetHash: run.VersionSetHash, RetryPolicyVersion: d.RetryPolicyVersion,
		MaxPayloadBytes: d.MaxPayloadBytes, ConfirmedToken: confirmed, IssuingToken: d.IssuingToken,
		Attempt: d.Attempt, GrantRevision: d.GrantRevision, RetryCutoffAt: d.RetryCutoffAt,
	}
}

// again schedules the next poll of a job that has not ended.
func (s *Service) again(h *held) {
	h.dispatch.NextAttemptAt = h.now.Add(s.settings.Interval)
	h.release(port.PhaseSubmitted)
}

// delay is min(first*2^doublings, 5m) plus at most maxJitter.
func (s *Service) delay(first time.Duration, doublings int) time.Duration {
	delay := first
	for range doublings {
		if delay >= maxFailureDelay {
			break
		}
		delay *= 2
	}

	return min(delay, maxFailureDelay) + time.Duration(s.dependencies.Jitter()*float64(maxJitter))
}

// backOff keeps a job that a call could not move on. The count of failures is stored, so a restart continues it.
func (s *Service) backOff(h *held, why string) {
	delay := s.delay(firstFailureDelay, h.dispatch.PollFailures)

	h.dispatch.PollFailures++
	h.dispatch.LastFailureCode = why
	h.dispatch.NextAttemptAt = h.now.Add(delay)
	h.release(port.PhaseSubmitted)
}

// obsolete stops the work without failing the Run (ADR-102).
func (h *held) obsolete() {
	h.release(port.PhaseObsolete)
}

// hold stops polling a job that cannot be judged and leaves the Run running (D13-6).
func (h *held) hold(why string) {
	h.dispatch.LastFailureCode = why
	h.release(port.PhaseHeld)
}

// fail closes the Run and its Dispatch together (D13-7).
func (h *held) fail(ctx context.Context, ending track.Ending) error {
	h.run = h.run.Fail(domain.Failure{Code: ending.Code, Retryable: ending.Retryable}, h.now)
	h.dispatch.LastFailureCode = ending.Code
	h.release(port.PhaseFailed)

	return h.store.SaveRun(ctx, h.run)
}
