package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// RequireOpenTransition takes the shared transition lock and then reads the pause flag in a second statement,
// so a pause that committed while this transaction waited is observed. A paused control refuses every
// admission, including the recovery of an earlier one; the client repeats the same key.
func RequireOpenTransition(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope) error {
	if _, err := scope.Exec(ctx, pool, `SELECT pg_advisory_xact_lock_shared(hashtext(current_schema()), 28028)`); err != nil {
		return transitionFault(ctx, err)
	}

	var paused bool
	if err := scope.Scan(ctx, pool, `SELECT paused FROM trading_normalization_transition WHERE singleton`, nil, &paused); err != nil {
		return transitionFault(ctx, err)
	}
	if paused {
		return importvalidate.ErrUnavailable
	}

	return nil
}

func transitionFault(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	_ = err
	return importvalidate.ErrUnavailable
}

// LockValidateMember uses the Auth-owned validation function and shares the Member row lock with the
// admission transaction. The function name is a candidate until Auth defines it.
func LockValidateMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, member, revision int64) error {
	return lockRunMember(ctx, pool, scope, `SELECT lock_trading_import_validate_member($1::bigint, $2::bigint)`, member, revision)
}

// LockRetryMember is the same lock through the function of the retry permission (ADR-110).
func LockRetryMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, member, revision int64) error {
	return lockRunMember(ctx, pool, scope, `SELECT lock_trading_import_retry_member($1::bigint, $2::bigint)`, member, revision)
}

func lockRunMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, query string, member, revision int64) error {
	if member <= 0 || revision <= 0 {
		return importvalidate.ErrAuthorityUnavailable
	}

	var allowed pgtype.Bool
	err := scope.Scan(ctx, pool, query, []any{member, revision}, &allowed)
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if err != nil || !allowed.Valid {
		return importvalidate.ErrAuthorityUnavailable
	}
	if !allowed.Bool {
		return importvalidate.ErrAuthorityDenied
	}

	return nil
}
