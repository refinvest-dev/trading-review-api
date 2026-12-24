package application

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/port"
)

// Prepare takes one Run in its queue entry: it builds and binds the input files under a claim and moves the
// Dispatch on.
func (s *Service) Prepare(ctx context.Context) (bool, error) {
	claim, found, err := s.claim(ctx, port.PhasePrepare, s.settings.PrepareLease)
	if err != nil || !found {
		return false, err
	}

	work, cancel := context.WithTimeout(ctx, workDeadline(s.settings.PrepareLease))
	defer cancel()
	result, prepareErr := s.dependencies.Prepare(work, preparation.Claim{
		RunID: claim.RunID, Epoch: claim.Epoch, Nonce: claim.Nonce,
	})
	// A stopping Worker leaves the lease to run out; the next claim continues from what was stored.
	if err := ctx.Err(); err != nil {
		return true, err
	}

	var reason error
	err = s.underClaim(ctx, claim, func(ctx context.Context, h *held) error {
		reason = nil
		if !h.closed && prepareErr == nil && result.State == preparation.Failed && result.Failure.Code == codeInternal {
			reason = contract.ErrDefect
		}

		return s.prepared(ctx, h, result, prepareErr)
	})

	return true, report(ctx, reason, err)
}

// prepared stores what the preparation found. Its own parent check decides whether the Run is closed: an
// obsolete answer under open parents is retried like a temporary failure.
func (s *Service) prepared(ctx context.Context, h *held, result preparation.Result, err error) error {
	switch {
	case h.closed:
		h.obsolete()
	case err == nil && result.State == preparation.Failed:
		return h.fail(ctx, result.Failure.Code, result.Failure.Retryable)
	case err == nil && result.State == preparation.Bound:
		h.release(port.PhaseReady)
		h.dispatch.NextAttemptAt = h.now
	case h.expired():
		return h.fail(ctx, preparation.CodeTemporaryDependency, true)
	default:
		h.wait(s.backoff(h.dispatch.PrepareFailures, maxStageDelay))
		h.dispatch.PrepareFailures++
		h.dispatch.LastFailureCode = preparation.CodeTemporaryDependency
		h.release(port.PhasePrepare)
	}

	return nil
}
