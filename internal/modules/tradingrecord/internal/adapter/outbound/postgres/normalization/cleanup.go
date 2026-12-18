package normalization

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var _ persistence.CleanupStore = (*Cleanup)(nil)

// Cleanup removes working rows on the pool.
type Cleanup struct{ pool *pgxpool.Pool }

func NewCleanup(pool *pgxpool.Pool) *Cleanup { return &Cleanup{pool: pool} }

// DiscardFinishedStages keeps the stage of a RESULT_READY Run whose scope closed: the receiver still reads its
// header to say that the result was discarded.
func (c *Cleanup) DiscardFinishedStages(ctx context.Context, limit int) (int, error) {
	tag, err := c.pool.Exec(ctx, `
WITH finished AS (
  SELECT s.run_id FROM trading_normalization_result_staging s
  JOIN trading_normalization_runs r ON r.id=s.run_id
  WHERE r.status IN ('TERMINAL_FAILURE','OBSOLETE','PUBLISHED')
  ORDER BY s.updated_at LIMIT $1 FOR UPDATE OF s SKIP LOCKED)
DELETE FROM trading_normalization_result_staging s USING finished WHERE s.run_id=finished.run_id`, limit)
	return int(tag.RowsAffected()), err
}

// DiscardSettledAcknowledgements never removes a PENDING row: it is delivered after its Session is gone.
func (c *Cleanup) DiscardSettledAcknowledgements(ctx context.Context, limit int) (int, error) {
	tag, err := c.pool.Exec(ctx, `
WITH settled AS (
  SELECT a.id FROM trading_normalization_ack_dispatches a
  WHERE a.status<>'PENDING'
    AND NOT EXISTS (SELECT 1 FROM trading_import_sessions s WHERE s.id=a.core_import_session_id)
  ORDER BY a.updated_at LIMIT $1 FOR UPDATE OF a SKIP LOCKED)
DELETE FROM trading_normalization_ack_dispatches a USING settled WHERE a.id=settled.id`, limit)
	return int(tag.RowsAffected()), err
}
