package tradingrecord

import (
	"context"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ImportPinProfile preserves the root name for the shared public composition value.
// It is not an HTTP DTO; approval remains a trusted dependency's responsibility.
type ImportPinProfile = command.PinProfile

// ImportPinOrigin preserves the root's public composition name.
type ImportPinOrigin = command.PinOrigin

type ImportCreationOptions struct {
	NextID             func(context.Context) (int64, error)
	ReplayProbeTimeout time.Duration
	Now                func() time.Time
	AuthorizeOwner     func(context.Context, string) error
	ResolvePins        func(context.Context, *string) (ImportPinProfile, error)
}

// NewImportCreator installs no route/schema/default approval.
func (m *Module) NewImportCreator(runner *database.Runner, options ImportCreationOptions) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil {
		return nil, command.ErrUnavailable
	}

	return composition.NewImportCreator(
		m.pool, runner, options.NextID, options.Now, options.AuthorizeOwner, options.ResolvePins, options.ReplayProbeTimeout,
	)
}
