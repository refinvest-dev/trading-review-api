package application

import (
	"context"
	"errors"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// Publish completes the Run of one sealed stage (D14-5). The result, the Run, the latest pointer of the Book, the
// Dispatch and the acknowledgement change in one transaction or not at all.
func (s *Service) Publish(ctx context.Context) (bool, error) {
	claim, found, err := s.claim(ctx, s.settings.ShortLease, s.dependencies.Queue.ClaimSealed)
	if err != nil || !found {
		return false, err
	}

	var reason error
	err = s.underClaim(ctx, &claim, func(ctx context.Context, h *held) (bool, error) {
		var err error
		reason, err = h.publish(ctx)

		return true, err
	})
	switch {
	case err == nil:
		return true, reason
	case errors.Is(err, errStale):
		return true, nil
	}

	return true, s.postpone(ctx, &claim)
}

// postpone waits before the next attempt of a publication that failed. The stage is complete, so neither the
// expiry of the payload nor the number of attempts ends it. When the commit was made after all and only its answer
// was lost, the claim is no longer current and nothing is written.
func (s *Service) postpone(ctx context.Context, claim *port.Claim) error {
	// A stopping Worker leaves the claim; its lease ends and the stage is published by the next one.
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.underClaim(ctx, claim, func(_ context.Context, h *held) (bool, error) {
		s.backOff(h, waitingPublication)

		return true, nil
	})
	if errors.Is(err, errStale) {
		return nil
	}

	return unavailable(ctx)
}

// publish decides from what is locked and then writes. Nothing is written before every check has passed.
func (h *held) publish(ctx context.Context) (reason, err error) {
	stage, found, err := h.store.LoadSealed(ctx, h.run.ID)
	if err != nil {
		return nil, err
	}
	d := &h.dispatch
	// The receipt sealed only a stage whose descriptor named the confirmed attempt and a live generation.
	terminal := result.Terminal{
		RunID: h.run.ID, JobID: d.JobID, PayloadID: stage.PayloadID, PayloadSHA256: stage.PayloadSHA256,
		ResultHash: stage.ResultHash, AttemptToken: d.AttemptToken, ExpiresAt: d.ExpiresAt,
	}
	if h.closed {
		return nil, h.obsolete(ctx, &terminal)
	}

	completed := h.run.Complete(h.now)
	publishedAt := *completed.CompletedAt
	ack, ackErr := terminal.Persisted(publishedAt)
	if h.broken || !found || stage.ClaimEpoch >= d.ClaimEpoch || stage.PayloadID != d.PayloadID ||
		stage.ResultHash != d.ResultHash || ackErr != nil {
		h.hold(heldBroken)
		return contract.ErrHeld, nil
	}
	latest, moves, err := h.takesLatest(ctx)
	if errors.Is(err, errPointer) {
		h.hold(heldBroken)
		return contract.ErrHeld, nil
	}
	if err != nil {
		return nil, err
	}

	if err := h.store.PublishStage(ctx, h.run.ID, stage.ClaimEpoch, publishedAt); err != nil {
		return nil, err
	}
	if err := h.store.SaveRun(ctx, completed); err != nil {
		return nil, err
	}
	if moves {
		if err := h.latest.MoveLatest(ctx, h.run.OwnerID, h.run.BookID, latest, h.run.ID); err != nil {
			return nil, err
		}
	}
	d.Failures, d.LastFailureCode = 0, ""
	h.release(port.PhasePublished)

	return nil, h.store.AddAcknowledgement(ctx, ack, publishedAt)
}

// errPointer is a latest pointer to a Run that is not one of the Book.
var errPointer = errors.New("latest analysis pointer names no run of the book")

// takesLatest reads what the Book points to and whether the Run replaces it. The Book lock keeps both until the
// transaction ends.
func (h *held) takesLatest(ctx context.Context) (latest record.Latest, moves bool, err error) {
	if !h.run.PublishAsLatest {
		return record.Latest{}, false, nil
	}
	if latest, err = h.latest.Latest(ctx, h.run.OwnerID, h.run.BookID); err != nil {
		return record.Latest{}, false, err
	}

	var current *domain.Run
	if latest.RunID != 0 {
		run, found, err := h.store.LoadRun(ctx, latest.RunID)
		if err != nil {
			return record.Latest{}, false, err
		}
		if !found || run.BookID != h.run.BookID {
			return record.Latest{}, false, errPointer
		}
		current = &run
	}

	return latest, h.run.TakesLatest(latest.RevisionID, current), nil
}
