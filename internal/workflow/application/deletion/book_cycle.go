package deletion

import (
	"context"
	"slices"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type BookEffects struct {
	Normalization bookdelete.PurgeNormalization
	RunCopy       bookdelete.PurgeRunCopy
	SessionCopy   bookdelete.PurgeSessionCopy
	ArtifactCopy  bookdelete.PurgeArtifactCopy
	LegacyCopy    bookdelete.PurgeLegacyCopy
	RawObject     bookdelete.PurgeRawObject
}

type BookCycle struct {
	worker  *BookWorker
	effects BookEffects
}

func NewBookCycle(worker *BookWorker, effects BookEffects) *BookCycle {
	return &BookCycle{worker: worker, effects: effects}
}

// Tick claims one request. It stops after an item or checkpoint consumes the
// lease. Phase transitions that retain the lease return its new version.
func (c *BookCycle) Tick(ctx context.Context, leaseFor time.Duration) error {
	lease, err := c.worker.Claim(ctx, leaseFor)
	if err != nil || lease == nil {
		return err
	}
	if lease.Phase == bookdelete.PhaseRequested {
		started, err := c.worker.BeginCancellation(ctx, *lease)
		if err != nil {
			return err
		}
		lease = &started
	}

	switch lease.Phase {
	case bookdelete.PhaseCancellingJobs:
		return c.cancelAndVerify(ctx, *lease)
	case bookdelete.PhasePurgingPrimary:
		return c.purgePrimary(ctx, *lease)
	case bookdelete.PhasePurgingObjects:
		return c.purgeObjects(ctx, *lease)
	default:
		return bookdelete.ErrPlanPhase
	}
}

func (c *BookCycle) cancelAndVerify(ctx context.Context, lease bookdelete.Lease) error {
	components, err := c.worker.LoadCheckpoints(ctx, lease)
	if err != nil {
		return err
	}
	if !slices.Contains(components, "COMPUTE_RUNTIME") {
		remote, err := c.worker.ProcessNormalization(ctx, lease, c.effects.Normalization)
		if err != nil || remote.Valid() {
			return err
		}
		_, err = c.worker.VerifyComputeRuntime(ctx, lease)
		return err
	}
	if !slices.Contains(components, "TEMPORARY_COPIES") {
		return c.purgeCopies(ctx, lease)
	}

	started, err := c.worker.BeginPrimaryPurge(ctx, lease)
	if err != nil || started == nil {
		return err
	}
	_, err = c.worker.PurgePrimary(ctx, *started)
	return err
}

func (c *BookCycle) purgeCopies(ctx context.Context, lease bookdelete.Lease) error {
	result, err := c.worker.ProcessRunCopy(ctx, lease, c.effects.RunCopy)
	if err != nil || result != bookdelete.CopyNoWork {
		return err
	}
	result, err = c.worker.ProcessSessionCopy(ctx, lease, c.effects.SessionCopy)
	if err != nil || result != bookdelete.CopyNoWork {
		return err
	}
	result, err = c.worker.ProcessArtifactCopy(ctx, lease, c.effects.ArtifactCopy)
	if err != nil || result != bookdelete.CopyNoWork {
		return err
	}
	result, err = c.worker.ProcessLegacyCopy(ctx, lease, c.effects.LegacyCopy)
	if err != nil || result != bookdelete.CopyNoWork {
		return err
	}

	_, err = c.worker.VerifyTemporaryCopies(ctx, lease)
	return err
}

func (c *BookCycle) purgePrimary(ctx context.Context, lease bookdelete.Lease) error {
	components, err := c.worker.LoadCheckpoints(ctx, lease)
	if err != nil {
		return err
	}
	if !slices.Contains(components, "PRIMARY_DATA") {
		_, err := c.worker.PurgePrimary(ctx, lease)
		return err
	}

	started, err := c.worker.BeginObjectPurge(ctx, lease)
	if err != nil || started == nil {
		return err
	}
	return c.purgeObjects(ctx, *started)
}

func (c *BookCycle) purgeObjects(ctx context.Context, lease bookdelete.Lease) error {
	result, err := c.worker.ProcessRawObject(ctx, lease, c.effects.RawObject)
	if err != nil || result != bookdelete.CopyNoWork {
		return err
	}
	raw, err := c.worker.VerifyRawStorage(ctx, lease)
	if err != nil || raw != bookdelete.RawStorageAlreadyRecorded {
		return err
	}

	_, err = c.worker.Complete(ctx, lease)
	return err
}
