package normalization

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

var (
	ErrCleanupInput       = errors.New("invalid Normalization cleanup settings")
	ErrCleanupUnavailable = errors.New("normalization cleanup is unavailable")
)

const cleanupBatch = 100

// Cleaner removes working copies that no later step reads. It decides nothing about a Run or a Session.
type Cleaner struct {
	store  persistence.CleanupStore
	spools storage.SpoolSweeper
}

func NewCleaner(store persistence.CleanupStore, spools storage.SpoolSweeper) (*Cleaner, error) {
	if store == nil || spools == nil {
		return nil, ErrCleanupInput
	}
	return &Cleaner{store: store, spools: spools}, nil
}

// Execute runs one pass and reports whether rows may be left for another.
func (c *Cleaner) Execute(ctx context.Context) (bool, error) {
	stages, stageErr := c.store.DiscardFinishedStages(ctx, cleanupBatch)
	acknowledgements, ackErr := c.store.DiscardSettledAcknowledgements(ctx, cleanupBatch)
	_, sweepErr := c.spools.Sweep(ctx)
	// One failing part must not keep the others from running.
	if stageErr != nil || ackErr != nil || sweepErr != nil {
		if cause := ctx.Err(); cause != nil {
			return false, cause
		}
		return false, ErrCleanupUnavailable
	}
	return stages == cleanupBatch || acknowledgements == cleanupBatch, nil
}
