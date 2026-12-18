package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationpoll"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NormalizationPollOptions configure the polling of submitted Normalization jobs.
type NormalizationPollOptions = composition.NormalizationPollOptions

// NormalizationPoller is one poll tick. A scheduler owns when to call it.
type NormalizationPoller struct {
	Tick  normalizationpoll.Tick
	Close func()
}

// NewNormalizationPoller prepares the capability for trusted composition. It installs no Worker.
func (m *Module) NewNormalizationPoller(runner *database.Runner, options NormalizationPollOptions) (NormalizationPoller, error) {
	if m == nil {
		return NormalizationPoller{}, normalizationpoll.ErrUnavailable
	}
	tick, close, err := composition.NewNormalizationPoller(m.pool, runner, options)
	if err != nil {
		return NormalizationPoller{}, err
	}
	return NormalizationPoller{Tick: tick, Close: close}, nil
}
