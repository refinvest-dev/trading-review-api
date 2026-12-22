package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func (s *Store) LockMemberAuthority(ctx context.Context, owner account.OwnerID, revision int64) error {
	if err := s.requireReadCommitted(ctx); err != nil {
		return authorityError(err)
	}

	// Core Auth owns the definer function and its grants. It holds the locks until this Tx ends.
	var allowed pgtype.Bool
	err := s.scope.Scan(ctx, s.pool, `SELECT lock_trading_book_delete_member($1::bigint, $2::bigint)`,
		[]any{int64(owner), revision}, &allowed)
	if err != nil {
		return authorityError(err)
	}
	if !allowed.Valid {
		return bookdelete.ErrAuthorityUnavailable
	}
	if !allowed.Bool {
		return bookdelete.ErrAuthorityDenied
	}

	return nil
}

func authorityError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return bookdelete.ErrAuthorityUnavailable
	}
}
