package importing

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

// CheckUpload checks relation visibility and access to the Member lock function.
// It performs no writes or Member decisions.
func CheckUpload(ctx context.Context, pool *pgxpool.Pool) error {
	var ready bool
	err := pool.QueryRow(ctx, `
SELECT COALESCE(has_function_privilege(to_regprocedure('lock_trading_import_upload_member(bigint,bigint)'), 'EXECUTE'), false)
   AND to_regclass('trading_raw_upload_candidates') IS NOT NULL
   AND to_regclass('trading_source_artifacts') IS NOT NULL
   AND to_regclass('trading_import_sessions') IS NOT NULL
   AND to_regclass('trading_idempotency') IS NOT NULL`).Scan(&ready)
	if err != nil {
		return safe(err)
	}
	if !ready {
		return importartifact.ErrUnavailable
	}
	return nil
}
