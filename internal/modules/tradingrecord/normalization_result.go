package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationresult"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NormalizationResultOptions configure the receipt of completed Normalization results.
type NormalizationResultOptions = composition.NormalizationResultOptions

// NormalizationReceiver is one tick that receives, verifies and publishes a result. A scheduler owns when to call it.
type NormalizationReceiver struct {
	Tick  normalizationresult.Tick
	Close func()
}

// NewNormalizationReceiver prepares the capability for trusted composition. It installs no Worker.
func (m *Module) NewNormalizationReceiver(runner *database.Runner, options NormalizationResultOptions) (NormalizationReceiver, error) {
	if m == nil {
		return NormalizationReceiver{}, normalizationresult.ErrUnavailable
	}
	tick, close, err := composition.NewNormalizationReceiver(m.pool, runner, options)
	if err != nil {
		return NormalizationReceiver{}, err
	}
	return NormalizationReceiver{Tick: tick, Close: close}, nil
}
