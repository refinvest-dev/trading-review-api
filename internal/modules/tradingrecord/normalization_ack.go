package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationack"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
)

// NormalizationAckOptions configure the delivery of result acknowledgements.
type NormalizationAckOptions = composition.NormalizationAckOptions

// NormalizationAcknowledger is one delivery tick. A scheduler owns when to call it.
type NormalizationAcknowledger struct {
	Tick  normalizationack.Tick
	Close func()
}

// NewNormalizationAcknowledger prepares the capability for trusted composition. It installs no Worker.
func (m *Module) NewNormalizationAcknowledger(options NormalizationAckOptions) (NormalizationAcknowledger, error) {
	if m == nil {
		return NormalizationAcknowledger{}, normalizationack.ErrUnavailable
	}
	tick, close, err := composition.NewNormalizationAcknowledger(m.pool, options)
	if err != nil {
		return NormalizationAcknowledger{}, err
	}
	return NormalizationAcknowledger{Tick: tick, Close: close}, nil
}
