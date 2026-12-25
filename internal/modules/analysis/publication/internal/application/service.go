// Package application receives the result of a completed Compute job and keeps it as a sealed stage (D14 of the
// analysis Worker design, steps 1 to 6).
//
// A tick claims one Dispatch with a queue-only statement. Compute, the disk and the pages of the Revision are used
// outside any transaction. Everything stored is written under the Account, Book and Session of the Run's Revision,
// the Run and the Dispatch, in that order, and only while the claim is current and nothing is being deleted.
package application

import (
	"context"
	"errors"
	"time"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
)

// The backoff of an attempt that did not finish, the same as of a status call.
const (
	firstFailureDelay = 5 * time.Second
	maxFailureDelay   = 5 * time.Minute
	maxJitter         = 250 * time.Millisecond
)

// Why a Dispatch waits or stopped. These are diagnostic state, not public failure codes.
const (
	waitingUnavailable = "RESULT_UNAVAILABLE"
	waitingRefused     = "COMPUTE_ACCESS_REFUSED"
	waitingLocal       = "RESULT_STAGING_UNAVAILABLE"
	heldUnknown        = "RESULT_NOT_AVAILABLE"
	heldStale          = "STALE_RESULT"
	heldBroken         = "STORED_STATE_MISMATCH"
)

type Dependencies struct {
	Queue     port.Queue
	WithTx    port.Tx
	Compute   port.Compute
	Spools    port.Spools
	Revisions analyticsrevision.Reader

	// NewResultID allocates outside any transaction of this feature.
	NewResultID func(context.Context) (int64, error)
	// NewNonce names a claim.
	NewNonce func() (string, error)
	// Jitter returns a value in [0,1).
	Jitter func() float64
}

type Settings struct {
	// Lease covers one whole receipt. It is not renewed.
	Lease time.Duration
	// PageSize is how many references of the Revision one read takes.
	PageSize int
	// ChunkBatch and RowBatch bound what one staging transaction writes.
	ChunkBatch int
	RowBatch   int
}

type Service struct {
	dependencies Dependencies
	settings     Settings
}

func New(dependencies Dependencies, settings Settings) (*Service, error) {
	d := dependencies
	if d.Queue == nil || d.WithTx == nil || d.Compute == nil || d.Spools == nil || d.Revisions == nil ||
		d.NewResultID == nil || d.NewNonce == nil || d.Jitter == nil || settings.Lease <= 0 ||
		settings.PageSize < 1 || settings.PageSize > analyticsrevision.MaxPageSize || settings.ChunkBatch < 1 ||
		settings.RowBatch < 1 {
		return nil, contract.ErrInvalidArgument
	}

	return &Service{dependencies: d, settings: settings}, nil
}

// held is what one transaction holds of a claimed Dispatch.
type held struct {
	store    port.Store
	run      domain.Run
	dispatch port.Dispatch
	// now is the database clock after the locks.
	now time.Time
	// closed is a source that is being deleted or is inactive, or a Run that no longer runs.
	closed bool
	// broken is a source that no longer agrees with what admission pinned.
	broken bool
}

// errStale is a claim another writer has replaced or closed. Its holder writes nothing more.
var errStale = errors.New("analysis dispatch claim is no longer current")

// underClaim runs change in one transaction that holds the parents, the Run and the Dispatch, only while claim is
// current, and then stores the Dispatch if change says so. claim follows the version that was stored. It returns
// errStale for a claim that is not current and for a Run that is gone.
func (s *Service) underClaim(ctx context.Context, claim *port.Claim,
	change func(context.Context, *held) (save bool, err error),
) error {
	version := claim.Version
	err := s.dependencies.WithTx(ctx, func(ctx context.Context, store port.Store, lock record.LockSource) error {
		seen, found, err := store.LoadRun(ctx, claim.RunID)
		if err != nil {
			return err
		}
		if !found {
			return errStale
		}

		current := held{store: store}
		source, err := lock(ctx, seen.OwnerID, seen.RevisionID)
		switch {
		case errors.Is(err, record.ErrNotFound), errors.Is(err, record.ErrDeleted):
			current.closed = true
		case errors.Is(err, record.ErrIntegrity):
			current.broken = true
		case err != nil:
			return err
		}

		if current.run, found, err = store.LockRun(ctx, claim.RunID); err != nil {
			return err
		}
		if !found {
			return errStale
		}
		if current.dispatch, found, err = store.LockDispatch(ctx, claim.RunID); err != nil {
			return err
		}
		if current.now, err = store.Now(ctx); err != nil {
			return err
		}
		d := current.dispatch
		// An expired lease is not taken back, even when nobody claimed the Dispatch since.
		if !found || d.Phase != port.PhaseResultReady || d.ClaimEpoch != claim.Epoch || d.LeaseNonce != claim.Nonce ||
			d.Version != claim.Version || !d.LeaseUntil.After(current.now) {
			return errStale
		}

		if current.run.Status != domain.StatusRunning {
			current.closed = true
		}
		if !current.closed && !current.broken && !pinnedBy(current.run, source) {
			current.broken = true
		}

		save, err := change(ctx, &current)
		if err != nil || !save {
			return err
		}
		current.dispatch.Version++
		version = current.dispatch.Version

		return store.SaveDispatch(ctx, current.dispatch, current.now)
	})
	if err == nil {
		claim.Version = version
	}

	return err
}

// pinnedBy reports whether the Revision is still the one the admission of the Run pinned.
func pinnedBy(run domain.Run, source record.Source) bool {
	return source.BookID == run.BookID && source.SessionID == run.SessionID &&
		source.LedgerContentHash == run.LedgerContentHash && source.ManifestHash == run.ManifestHash
}

// stop is why a receipt ends before its stage is sealed. It is an error so that every step can return it.
type stop struct {
	// code fails the Run. Without it, why holds the Dispatch or lets it wait for the next attempt.
	code string
	why  string
	hold bool
	// mismatch is a complete download with a wrong length or hash. The first one waits and the second one fails.
	mismatch bool
	// reason names why a person is needed, if one is.
	reason error
}

func (s stop) Error() string { return "analysis result was not received: " + s.code + s.why }

func failed(code string) stop {
	s := stop{code: code}
	if code == result.CodeInternal {
		s.reason = contract.ErrDefect
	}

	return s
}

func heldBy(why string) stop { return stop{why: why, hold: true, reason: contract.ErrHeld} }

func waiting(why string) stop { return stop{why: why} }

// settle stores why the receipt ended. ctx is the one of the tick: the time the work may take can be over.
func (s *Service) settle(ctx context.Context, claim *port.Claim, cause error) error {
	if cause == nil || errors.Is(cause, errStale) {
		return nil
	}
	// A stopping Worker leaves the claim; its lease ends and the result is received again.
	if err := ctx.Err(); err != nil {
		return err
	}
	var ending stop
	if !errors.As(cause, &ending) {
		ending = waiting(waitingLocal)
	}

	var reason error
	err := s.underClaim(ctx, claim, func(ctx context.Context, h *held) (bool, error) {
		var err error
		reason, err = s.end(ctx, h, ending)

		return true, err
	})
	switch {
	case errors.Is(err, errStale):
		return nil
	case err != nil:
		return unavailable(ctx)
	}

	return reason
}

// end moves the Dispatch, and the Run when it fails, to what ending says. A source that closed in the meantime
// comes first: its Run never fails (ADR-102).
func (s *Service) end(ctx context.Context, h *held, ending stop) (reason, err error) {
	switch {
	case h.closed:
		h.release(port.PhaseObsolete)
		return nil, h.store.DropStage(ctx, h.run.ID)
	case h.broken:
		ending = heldBy(heldBroken)
	}

	switch {
	case ending.hold:
		h.dispatch.LastFailureCode = ending.why
		h.release(port.PhaseHeld)

		return ending.reason, h.store.DropStage(ctx, h.run.ID)
	case ending.mismatch && !h.dispatch.TransferMismatched:
		h.dispatch.TransferMismatched = true
		ending = waiting(ending.code)
	}

	if ending.code == "" {
		if h.expired() {
			ending = failed(result.CodePayloadExpired)
		} else {
			s.backOff(h, ending.why)
			return ending.reason, nil
		}
	}

	return ending.reason, h.fail(ctx, ending.code)
}

// backOff keeps the Dispatch for another attempt. The count is stored, so a restart continues it.
func (s *Service) backOff(h *held, why string) {
	delay := firstFailureDelay
	for range h.dispatch.Failures {
		if delay >= maxFailureDelay {
			break
		}
		delay *= 2
	}
	delay = min(delay, maxFailureDelay) + time.Duration(s.dependencies.Jitter()*float64(maxJitter))

	h.dispatch.Failures++
	h.dispatch.LastFailureCode = why
	h.dispatch.NextAttemptAt = h.now.Add(delay)
	h.release(port.PhaseResultReady)
}

// expired reports that Compute may have dropped the payload. Nothing can be received after that.
func (h *held) expired() bool {
	return !h.dispatch.ExpiresAt.IsZero() && !h.now.Before(h.dispatch.ExpiresAt)
}

// fail closes the Run and its Dispatch together and leaves nothing of the result. A new Run of the same Revision
// is a decision of the user, so the failure is never retryable (D14-4).
func (h *held) fail(ctx context.Context, code string) error {
	h.run = h.run.Fail(domain.Failure{Code: code}, h.now)
	h.dispatch.LastFailureCode = code
	h.release(port.PhaseFailed)
	if err := h.store.DropStage(ctx, h.run.ID); err != nil {
		return err
	}

	return h.store.SaveRun(ctx, h.run)
}

// release ends the lease and leaves the Dispatch in phase.
func (h *held) release(phase string) {
	h.dispatch.Phase = phase
	h.dispatch.LeaseNonce, h.dispatch.LeaseUntil = "", time.Time{}
}

// unavailable hides the cause of an infrastructure failure.
func unavailable(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return contract.ErrUnavailable
}
