package artifactdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// LockMember takes the Auth-owned shared Member lock for Raw-only DELETE in the
// admission Tx. A NULL answer means the approved revision is no longer current.
func LockMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	s := Store{pool: pool, scope: scope}
	if err := s.requireReadCommitted(ctx); err != nil {
		return memberAuthorityError(err)
	}

	var allowed pgtype.Bool
	err := scope.Scan(ctx, pool, "SELECT lock_trading_source_artifact_delete_member($1::bigint, $2::bigint)",
		[]any{owner, revision}, &allowed)
	if err != nil {
		return memberAuthorityError(err)
	}
	if !allowed.Valid {
		return artifactdelete.ErrAuthorityUnavailable
	}
	if !allowed.Bool {
		return artifactdelete.ErrAuthorityDenied
	}
	return nil
}

func memberAuthorityError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return artifactdelete.ErrAuthorityUnavailable
}
