package tradingrecord

import (
	"context"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type BookCreationOptions struct {
	NextID func(context.Context) (int64, error)
	Now    func() time.Time
	// AuthorizeOwner returns the verified Member policy revision.
	AuthorizeOwner func(context.Context, string) (int64, error)
}

type BookListOptions struct {
	AuthorizeOwner func(context.Context, string) error
}

// NewBookCreator provides an in-process command; it installs no schema or route.
func (m *Module) NewBookCreator(
	runner *database.Runner,
	options BookCreationOptions,
) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil {
		return nil, command.ErrUnavailable
	}

	return composition.NewBookCreator(m.pool, runner, options.NextID, options.Now, options.AuthorizeOwner)
}

// NewBookLister provides isolated metadata reads, not an HTTP/authentication profile.
func (m *Module) NewBookLister(
	runner *database.Runner,
	options BookListOptions,
) (func(context.Context, query.ListBooksQuery) (query.BookPage, error), error) {
	if m == nil {
		return nil, query.ErrUnavailable
	}

	return composition.NewBookLister(m.pool, runner, options.AuthorizeOwner)
}
