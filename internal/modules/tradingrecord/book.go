package tradingrecord

import (
	"context"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type BookCreationOptions struct {
	NextID func(context.Context) (int64, error)
	Now    func() time.Time
	// AuthorizeOwner returns the verified Member policy revision.
	AuthorizeOwner func(context.Context, string) (int64, error)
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
