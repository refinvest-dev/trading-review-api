package runrow

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// FindOwned reads one Run of the owner like Scan. found is false when it is absent or owned by someone else.
func FindOwned(
	ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, ownerID, runID int64,
) (run domain.Run, found bool, err error) {
	run, err = Scan(func(destinations ...any) error {
		return scope.Scan(ctx, pool, `SELECT `+Columns+` FROM trading_analysis_runs WHERE id=$1 AND owner_member_id=$2`,
			[]any{runID, ownerID}, destinations...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Run{}, false, nil
	}

	return run, err == nil, err
}

// InSnapshot reports whether every statement of the transaction sees the same snapshot.
func InSnapshot(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope) (bool, error) {
	var isolation string
	err := scope.Scan(ctx, pool, `SELECT current_setting('transaction_isolation')`, nil, &isolation)

	return isolation == "repeatable read", err
}
