package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func (s *Store) LockKey(ctx context.Context, owner account.OwnerID, key string) error {
	if err := s.requireReadCommitted(ctx); err != nil {
		return err
	}

	// Scope the lock to the actual mapping table, so different search paths resolving
	// the same table still serialize. Hash collisions only cause extra waiting.
	_, err := s.scope.Exec(ctx, s.pool, `
SELECT pg_advisory_xact_lock(hashtextextended(
    concat_ws('|', 'trading_idempotency'::regclass::oid::text, 'deleteTradingBook', $1::bigint::text, $2::text),
    0
))`, int64(owner), key)
	if err != nil {
		return unavailable(err)
	}

	return nil
}
