package application

import (
	"context"
	"strconv"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

const (
	maxCancelAttempts = 8
	// One key per Run, so that every send of the cancellation is the same one.
	cancelKeyPrefix = "trading-analysis-cancel-"
)

// Cancel sends one due cancellation of the job of a Run that this service closed (D13-7). The Run does not depend
// on it: after the last attempt the job is left to its cutoff and retention.
func (s *Service) Cancel(ctx context.Context) (bool, error) {
	nonce, err := s.dependencies.NewNonce()
	if err != nil {
		return false, contract.ErrUnavailable
	}
	claim, found, err := s.dependencies.Queue.ClaimCancellation(ctx, nonce, s.settings.Lease, maxCancelAttempts)
	if err != nil {
		return false, unavailable(ctx)
	}
	if !found {
		return false, nil
	}

	work, cancel := context.WithTimeout(ctx, s.settings.Lease-s.settings.Lease/10)
	defer cancel()
	outcome := s.dependencies.Compute.Cancel(work, claim.JobID, cancelKeyPrefix+strconv.FormatInt(claim.RunID, 10))
	if err := ctx.Err(); err != nil {
		return true, err
	}

	// A job that Compute does not have needs no cancellation either.
	again := outcome != port.Answered && outcome != port.NotFound && claim.Attempts < maxCancelAttempts
	delay := s.delay(firstFailureDelay, claim.Attempts-1)
	if err := s.dependencies.Queue.FinishCancellation(ctx, claim.Claim, again, delay); err != nil {
		return true, unavailable(ctx)
	}
	if outcome == port.Refused {
		return true, contract.ErrAccessRefused
	}

	return true, nil
}
