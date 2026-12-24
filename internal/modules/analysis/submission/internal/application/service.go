// Package application takes an admitted Run to a confirmed Compute job (D9 of the analysis Worker design).
//
// Every stage claims one Dispatch with a queue-only statement and then writes under the Account, Book and
// Session of the Run's Revision, the Run and the Dispatch, in that order. A write lands only while its claim is
// current. Compute is called outside any transaction, after the send fence is committed, so a Run that may have
// a job is never taken for one that cannot.
package application

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

type Dependencies struct {
	Queue   port.Queue
	WithTx  port.Tx
	Prepare preparation.Prepare
	Restore preparation.Restore
	Issue   inputgrant.Issue
	Compute port.Compute

	// NewNonce names a claim and NewAttemptToken the first Compute attempt of a Run.
	NewNonce        func() (string, error)
	NewAttemptToken func() (string, error)
	// Jitter returns a value in [0,1).
	Jitter func() float64
}

type Settings struct {
	PrepareLease time.Duration
	SubmitLease  time.Duration
	// MaxPayloadBytes is the result size the create negotiates. It is fixed for a Run at its first intent.
	MaxPayloadBytes int64
}

type Service struct {
	dependencies Dependencies
	settings     Settings
}

func New(dependencies Dependencies, settings Settings) (*Service, error) {
	d := dependencies
	if d.Queue == nil || d.WithTx == nil || d.Prepare == nil || d.Restore == nil || d.Issue == nil || d.Compute == nil ||
		d.NewNonce == nil || d.NewAttemptToken == nil || d.Jitter == nil ||
		settings.PrepareLease <= 0 || settings.SubmitLease <= 0 || settings.MaxPayloadBytes <= 0 {
		return nil, contract.ErrInvalidArgument
	}

	return &Service{dependencies: d, settings: settings}, nil
}

func (s *Service) claim(ctx context.Context, phase string, lease time.Duration) (port.Claim, bool, error) {
	nonce, err := s.dependencies.NewNonce()
	if err != nil {
		return port.Claim{}, false, contract.ErrUnavailable
	}
	claim, found, err := s.dependencies.Queue.Claim(ctx, phase, nonce, lease)
	if err != nil {
		return port.Claim{}, false, unavailable(ctx)
	}

	return claim, found, nil
}

// CountHeld is the number of Runs whose create is held.
func (s *Service) CountHeld(ctx context.Context) (int, error) {
	held, err := s.dependencies.Queue.CountHeld(ctx)
	if err != nil {
		return 0, unavailable(ctx)
	}

	return held, nil
}

// held is what one transaction holds of a claimed Dispatch.
type held struct {
	store    port.Store
	run      domain.Run
	dispatch port.Dispatch
	// now is the database clock after the locks (P11).
	now time.Time
	// closed is a source that is being deleted or is inactive, or a Run that no longer waits for a job.
	closed bool
	// broken is a source that no longer agrees with what admission pinned.
	broken bool
}

// errStale is a claim another writer has replaced or closed. Its holder writes nothing more.
var errStale = errors.New("analysis dispatch claim is no longer current")

// underClaim runs change in one transaction that holds the parents, the Run and the Dispatch, only while claim
// is current, and then stores the Dispatch. It returns errStale otherwise, and for a Run that is gone.
func (s *Service) underClaim(ctx context.Context, claim port.Claim,
	change func(context.Context, *held) error,
) error {
	return s.dependencies.WithTx(ctx, func(ctx context.Context, store port.Store, lock record.LockSource) error {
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
		if !found || d.Phase != claim.Phase || d.ClaimEpoch != claim.Epoch || d.LeaseNonce != claim.Nonce ||
			d.Version != claim.Version || !d.LeaseUntil.After(current.now) {
			return errStale
		}

		if current.run.Status != domain.StatusPending {
			current.closed = true
		}
		if !current.closed && !current.broken && !pinnedBy(current.run, source) {
			current.broken = true
		}

		if err := change(ctx, &current); err != nil {
			return err
		}
		current.dispatch.Version++

		return store.SaveDispatch(ctx, current.dispatch, current.now)
	})
}

// pinnedBy reports whether the Revision is still the one the admission of the Run pinned.
func pinnedBy(run domain.Run, source record.Source) bool {
	return source.BookID == run.BookID && source.SessionID == run.SessionID &&
		source.LedgerContentHash == run.LedgerContentHash && source.ManifestHash == run.ManifestHash
}

// release ends the lease and leaves the Dispatch in phase.
func (h *held) release(phase string) {
	h.dispatch.Phase = phase
	h.dispatch.LeaseNonce, h.dispatch.LeaseUntil = "", time.Time{}
}

// obsolete stops the work without failing the Run (ADR-102). The send fence, when there is one, stays: it is
// what says that Compute may hold something of this Run.
func (h *held) obsolete() {
	h.release(port.PhaseObsolete)
}

// fail closes the Run and its Dispatch together (D9-5).
func (h *held) fail(ctx context.Context, code string, retryable bool) error {
	h.run = h.run.Fail(domain.Failure{Code: code, Retryable: retryable}, h.now)
	h.dispatch.LastFailureCode = code
	h.release(port.PhaseFailed)

	return h.store.SaveRun(ctx, h.run)
}

// expired reports that no new work of the Run may start.
func (h *held) expired() bool { return !h.now.Before(h.run.PreparationDeadline) }

// wait schedules the Dispatch after delay, but not later than the deadline, so a Run that runs out of time is
// closed then.
func (h *held) wait(delay time.Duration) {
	at := h.now.Add(delay)
	if at.After(h.run.PreparationDeadline) {
		at = h.run.PreparationDeadline
	}
	h.dispatch.NextAttemptAt = at
}

// outcome is what a tick returns after its claim: a claim that went stale is not an error of the tick.
func outcome(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, errStale) {
		return nil
	}

	return unavailable(ctx)
}

// unavailable hides the cause of an infrastructure failure.
func unavailable(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return contract.ErrUnavailable
}

// workDeadline is the part of a lease an attempt may use; the rest is for storing what it found (D9-4).
func workDeadline(lease time.Duration) time.Duration { return lease - lease/10 }
