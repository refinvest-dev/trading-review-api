package tradingrecord

import (
	"context"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// AccountCreationOptions requires an owner-bound authority check that returns the approved
// Member policy revision, and an independent durable ID capability.
type AccountCreationOptions struct {
	NextID         func(context.Context) (int64, error)
	Now            func() time.Time
	AuthorizeOwner func(context.Context, string) (int64, error)
}

type AccountListOptions struct {
	AuthorizeOwner func(context.Context, string) error
}

// NewAccountCreator provides an in-process command; it installs no route or default authority.
func (m *Module) NewAccountCreator(
	runner *database.Runner,
	options AccountCreationOptions,
) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil {
		return nil, command.ErrUnavailable
	}

	return composition.NewAccountCreator(m.pool, runner, options.NextID, options.Now, options.AuthorizeOwner)
}

// NewAccountLister provides isolated reads, not an HTTP/authentication profile.
func (m *Module) NewAccountLister(
	runner *database.Runner,
	options AccountListOptions,
) (func(context.Context, query.ListAccountsQuery) (query.AccountPage, error), error) {
	if m == nil {
		return nil, query.ErrUnavailable
	}

	return composition.NewAccountLister(m.pool, runner, options.AuthorizeOwner)
}
