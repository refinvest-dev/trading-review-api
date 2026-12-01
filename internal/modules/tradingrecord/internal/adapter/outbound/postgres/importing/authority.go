package importing

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Auth owns the function and runtime grant. The lock lasts until this scope ends.
func LockMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, member, revision int64) error {
	if member <= 0 || revision <= 0 {
		return command.ErrAuthorityUnavailable
	}

	var allowed pgtype.Bool
	err := scope.Scan(ctx, pool, `SELECT lock_trading_import_create_member($1::bigint, $2::bigint)`,
		[]any{member, revision}, &allowed)
	if err != nil {
		return errors.Join(command.ErrAuthorityUnavailable, err)
	}
	if !allowed.Valid {
		return command.ErrAuthorityUnavailable
	}
	if !allowed.Bool {
		return command.ErrAuthorityDenied
	}
	return nil
}
