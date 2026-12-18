package normalization

import (
	"context"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

const (
	transitionPaused = "NORMALIZATION_TRANSITION_PAUSED"
	// publicationDelay spaces the tries of a publication that waits for another process.
	publicationDelay = 5 * time.Second
)

// publish writes the verified stage as a Revision in one transaction, under the transition fence, the locked
// scope and the held lease.
func (r *Receiver) publish(ctx context.Context, run receipt, header persistence.StageHeader,
	verified domain.VerifiedResult,
) error {
	lookup := false
	err := r.deps.Record(ctx, func(ctx context.Context, store persistence.ResultStore) error {
		open, err := store.PublicationOpen(ctx)
		if err != nil {
			return err
		}
		current, err := store.LockPublicationScope(ctx, run.claim.ClaimedDispatch)
		if err != nil {
			return err
		}
		now := r.deps.Now()
		if !current {
			lookup, err = closeScope(ctx, store, run, now)
			return err
		}
		held, err := store.HoldLease(ctx, run.claim.ClaimedDispatch, now)
		if err != nil {
			return err
		}
		if !held {
			return errLeaseLost
		}
		if !open {
			_, err := store.HoldPublication(ctx, run.claim.ClaimedDispatch, transitionPaused,
				now.Add(publicationDelay), now)
			return err
		}
		available, err := store.LockRaw(ctx, run.claim.ClaimedDispatch, run.artifacts, now)
		if err != nil {
			return err
		}
		if !available {
			// The expiry process advances the deletion generation; a later claim then discards the result.
			_, err := store.HoldPublication(ctx, run.claim.ClaimedDispatch, domain.SourceExpired,
				now.Add(publicationDelay), now)
			return err
		}
		return store.Publish(ctx, persistence.Publication{Claim: run.claim, Header: header, Verified: verified,
			Artifacts: run.artifacts}, now)
	})
	if err == nil && lookup {
		return r.discardUnknown(ctx, run)
	}
	return err
}

// record checks the current scope and applies one decision. A closed scope settles the claim and reports false.
func (r *Receiver) record(ctx context.Context, run receipt,
	decision func(context.Context, persistence.ResultStore, time.Time) error,
) (bool, error) {
	current, lookup := false, false
	err := r.deps.Record(ctx, func(ctx context.Context, store persistence.ResultStore) error {
		ok, err := store.LockDispatchScope(ctx, run.claim.ClaimedDispatch)
		if err != nil {
			return err
		}
		current = ok
		now := r.deps.Now()
		if !ok {
			lookup, err = closeScope(ctx, store, run, now)
			return err
		}
		return decision(ctx, store, now)
	})
	if err == nil && lookup {
		err = r.discardUnknown(ctx, run)
	}
	return current && err == nil, err
}

// closeScope settles a claim whose Session or Book moved on. When the data was deleted, Compute is told to
// discard the payload; without its descriptor the claim is kept and true is returned.
func closeScope(ctx context.Context, store persistence.ResultStore, run receipt, now time.Time) (bool, error) {
	generation, err := store.StaleGeneration(ctx, run.claim.ClaimedDispatch)
	if err != nil {
		return false, err
	}
	if generation > run.claim.Generation {
		if run.header == nil {
			return true, nil
		}
		_, err := store.DiscardStale(ctx, run.claim, *run.header, generation, now)
		return false, err
	}
	return false, obsolete(ctx, store, run.claim.ClaimedDispatch, now)
}

func obsolete(ctx context.Context, store persistence.ResultStore, claim persistence.ClaimedDispatch,
	now time.Time,
) error {
	changed, err := store.MarkObsolete(ctx, claim, now)
	if err != nil || !changed {
		return err
	}
	return store.DiscardStage(ctx, claim.RunID)
}

// discardUnknown reads the descriptor of a deleted result so that its payload can be acknowledged. A payload
// Compute no longer describes, or that is not this Run's, is closed without an acknowledgement.
func (r *Receiver) discardUnknown(ctx context.Context, run receipt) error {
	lookup := r.deps.Compute.Result(ctx, run.claim.JobID)
	if err := ctx.Err(); err != nil {
		return err
	}
	// The expiry of the payload does not matter for discarding it.
	if lookup.Outcome == compute.ResultFound && r.checkDescriptor(run, lookup.Descriptor, true) == "" {
		header := stageHeader(lookup.Descriptor)
		run.header = &header
	}
	return r.deps.Record(ctx, func(ctx context.Context, store persistence.ResultStore) error {
		current, err := store.LockDispatchScope(ctx, run.claim.ClaimedDispatch)
		if err != nil || current {
			return err
		}
		now := r.deps.Now()
		if lookup.Outcome == compute.ResultRetry {
			if next, ok := r.nextAttempt(run, now); ok {
				_, err := store.RetryResult(ctx, run.claim.ClaimedDispatch, lookup.Code, next, now)
				return err
			}
		}
		if run.header == nil {
			return obsolete(ctx, store, run.claim.ClaimedDispatch, now)
		}
		_, err = closeScope(ctx, store, run, now)
		return err
	})
}
