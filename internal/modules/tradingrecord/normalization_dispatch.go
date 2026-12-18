package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationdispatch"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NormalizationDispatchOptions configure submission of admitted Normalization Runs to Compute.
type NormalizationDispatchOptions = composition.NormalizationDispatchOptions

// NormalizationDispatcher is one submit tick. A scheduler owns when to call it.
type NormalizationDispatcher struct {
	Tick  normalizationdispatch.Tick
	Close func()
}

// NewNormalizationDispatcher prepares the capability for trusted composition. It installs no Worker.
func (m *Module) NewNormalizationDispatcher(runner *database.Runner, options NormalizationDispatchOptions) (NormalizationDispatcher, error) {
	if m == nil {
		return NormalizationDispatcher{}, normalizationdispatch.ErrUnavailable
	}
	tick, close, err := composition.NewNormalizationDispatcher(m.pool, runner, options)
	if err != nil {
		return NormalizationDispatcher{}, err
	}
	return NormalizationDispatcher{Tick: tick, Close: close}, nil
}
