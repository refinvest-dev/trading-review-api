// Package application follows a confirmed Compute job until it ends (D13 of the analysis Worker design).
//
// A poll claims one Dispatch with a queue-only statement, looks at its source under the Account, Book and Session
// of the Run's Revision, the Run and the Dispatch, in that order, asks Compute outside any transaction and stores
// the answer under the same locks. A job that waits for grants gets them under the same claim: the intent is
// committed, the grants are issued and sent outside the transaction, and the reply is stored. A write lands only
// while the claim is current.
//
// A cancellation is of a Run that is already closed. It claims and finishes with queue-only statements.
package application

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

type Dependencies struct {
	Queue   port.Queue
	WithTx  port.Tx
	Compute port.Compute
	Issue   inputgrant.Issue
	Restore preparation.Restore

	// NewNonce names a claim, NewAttemptToken the next Compute attempt of a Run and NewUpdateKey one send of new
	// grants.
	NewNonce        func() (string, error)
	NewAttemptToken func() (string, error)
	NewUpdateKey    func() (string, error)
	// Jitter returns a value in [0,1).
	Jitter func() float64
}

type Settings struct {
	// Lease covers one status call, one grant update and the transactions around them. It is not renewed.
	Lease time.Duration
	// Interval is the wait until the next poll of a job that has not ended.
	Interval time.Duration
}

type Service struct {
	dependencies Dependencies
	settings     Settings
}

func New(dependencies Dependencies, settings Settings) (*Service, error) {
	d := dependencies
	if d.Queue == nil || d.WithTx == nil || d.Compute == nil || d.Issue == nil || d.Restore == nil || d.NewNonce == nil ||
		d.NewAttemptToken == nil || d.NewUpdateKey == nil || d.Jitter == nil ||
		settings.Lease <= 0 || settings.Interval <= 0 {
		return nil, contract.ErrInvalidArgument
	}

	return &Service{dependencies: d, settings: settings}, nil
}

// CountHeld is the number of Runs whose poll is held.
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
	// closed is a source that is being deleted or is inactive, or a Run that no longer runs.
	closed bool
	// broken is a source that no longer agrees with what admission pinned.
	broken bool
}

// errStale is a claim another writer has replaced or closed. Its holder writes nothing more.
var errStale = errors.New("analysis dispatch claim is no longer current")

// underClaim runs change in one transaction that holds the parents, the Run and the Dispatch, only while claim
// is current, and then stores the Dispatch if change says so. It returns errStale otherwise, and for a Run that
// is gone.
//
// Submission has its own version of this: it takes a Run that no longer waits for a job as closed, and here such
// a Run is the one that runs.
func (s *Service) underClaim(ctx context.Context, claim port.Claim,
	change func(context.Context, *held) (save bool, err error),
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
		if !found || d.Phase != port.PhaseSubmitted || d.ClaimEpoch != claim.Epoch || d.LeaseNonce != claim.Nonce ||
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
