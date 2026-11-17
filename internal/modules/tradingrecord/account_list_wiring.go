package tradingrecord

import (
	"context"
	"errors"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	reader "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type AccountListOptions struct {
	AuthorizeOwner func(context.Context, string) error
}

// NewAccountLister binds isolated in-process reads, not an HTTP/authentication profile.
func (m *Module) NewAccountLister(runner *database.Runner, options AccountListOptions) (func(context.Context, query.ListAccountsQuery) (query.AccountPage, error), error) {
	if m == nil || m.pool == nil || runner == nil || options.AuthorizeOwner == nil {
		return nil, query.ErrUnavailable
	}

	run := func(ctx context.Context, fn func(context.Context, persistence.AccountListReader) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error { return fn(ctx, reader.New(m.pool, scope)) })
		if err != nil {
			return errors.Join(query.ErrUnavailable, err)
		}

		return nil
	}
	s, err := service.NewAccountList(run, func(ctx context.Context, owner account.OwnerID) error {
		return options.AuthorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
	})
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}
