package deletion

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

// deadlineRecordDelay only has to be positive. A request that reached its
// 24-hour deadline becomes FAILED, so the delay is not used for scheduling.
const deadlineRecordDelay = time.Second

// RawArtifactCycle drives one Raw-only deletion request through its phases.
// Every step owns its transaction, so the cycle holds no transaction itself.
type RawArtifactCycle struct {
	execute   artifactdelete.Execution
	normalize artifactdelete.ProcessNormalization
	copies    artifactdelete.ProcessCopies
	objects   artifactdelete.ProcessRawObjects
}

func NewRawArtifactCycle(
	execute artifactdelete.Execution,
	normalize artifactdelete.ProcessNormalization,
	copies artifactdelete.ProcessCopies,
	objects artifactdelete.ProcessRawObjects,
) *RawArtifactCycle {
	return &RawArtifactCycle{execute: execute, normalize: normalize, copies: copies, objects: objects}
}

// Tick claims one request and stops after an item or checkpoint consumes the
// lease. Phase transitions keep the lease and continue with its new version.
// A pending step keeps the lease, so the request is retried after it expires.
func (c *RawArtifactCycle) Tick(ctx context.Context, leaseFor time.Duration) error {
	lease, err := c.execute.Claim(ctx, leaseFor)
	if err != nil || lease == nil {
		return err
	}

	current := *lease
	err = c.advance(ctx, &current)
	if errors.Is(err, artifactdelete.ErrExecutionDeadline) {
		return c.recordDeadline(ctx, current, err)
	}

	return err
}

func (c *RawArtifactCycle) advance(ctx context.Context, lease *artifactdelete.Lease) error {
	if lease.Phase == artifactdelete.PhaseRequested {
		started, err := c.execute.BeginCancellation(ctx, *lease)
		if err != nil {
			return err
		}
		*lease = started
	}

	switch lease.Phase {
	case artifactdelete.PhaseCancellingJobs:
		return c.cancelAndVerify(ctx, lease)
	case artifactdelete.PhasePurgingPrimary:
		return c.purgePrimary(ctx, lease)
	case artifactdelete.PhasePurgingObjects:
		return c.purgeObjects(ctx, *lease)
	default:
		return artifactdelete.ErrInvalidArgument
	}
}

func (c *RawArtifactCycle) cancelAndVerify(ctx context.Context, lease *artifactdelete.Lease) error {
	normalized, err := c.normalize(ctx, *lease)
	if err != nil || normalized.Receipt != nil || normalized.Checkpoint != artifactdelete.CheckpointAlreadyRecorded {
		return err
	}

	copied, err := c.copies(ctx, *lease)
	if err != nil || copied.Copy != nil || copied.Checkpoint != artifactdelete.CheckpointAlreadyRecorded {
		return err
	}

	started, err := c.execute.BeginPrimaryPurge(ctx, *lease)
	if err != nil {
		return err
	}
	*lease = started

	return c.purgePrimary(ctx, lease)
}

// A Raw-only request has no Book rows to purge. The phase is entered only to
// keep the shared phase order, so it moves straight on to the object phase.
func (c *RawArtifactCycle) purgePrimary(ctx context.Context, lease *artifactdelete.Lease) error {
	started, err := c.execute.BeginObjectPurge(ctx, *lease)
	if err != nil {
		return err
	}
	*lease = started

	return c.purgeObjects(ctx, started)
}

func (c *RawArtifactCycle) purgeObjects(ctx context.Context, lease artifactdelete.Lease) error {
	purged, err := c.objects(ctx, lease)
	if err != nil || purged.Object != nil || purged.Checkpoint != artifactdelete.CheckpointAlreadyRecorded {
		return err
	}

	keys, err := c.execute.VerifyRawKeys(ctx, lease)
	if err != nil || keys != artifactdelete.CheckpointAlreadyRecorded {
		return err
	}

	_, err = c.execute.Complete(ctx, lease)
	return err
}

// recordDeadline commits the terminal failure with the lease that hit the
// deadline. Another lease owner or a lost reply is reported as that error.
func (c *RawArtifactCycle) recordDeadline(ctx context.Context, lease artifactdelete.Lease, cause error) error {
	result, err := c.execute.Defer(ctx, lease, deadlineRecordDelay)
	if err != nil {
		return err
	}

	return &artifactdelete.ExecutionFailure{Terminal: result.Failed, Cause: cause}
}
