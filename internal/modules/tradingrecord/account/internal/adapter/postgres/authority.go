package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func (s *Store) LockOwnerAuthority(ctx context.Context, owner account.OwnerID, revision int64) error {
	if owner <= 0 || revision <= 0 {
		return command.ErrAuthorityUnavailable
	}

	if err := s.check(ctx); err != nil {
		return errors.Join(command.ErrAuthorityUnavailable, err)
	}

	var allowed pgtype.Bool
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT lock_trading_account_create_member($1::bigint, $2::bigint)`,
		[]any{int64(owner), revision},
		&allowed,
	)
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
