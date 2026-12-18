package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationcleanup"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
)

// NormalizationCleaner is one cleanup tick. A scheduler owns when to call it.
type NormalizationCleaner struct {
	Tick  normalizationcleanup.Tick
	Close func()
}

// NewNormalizationCleaner prepares the capability for trusted composition. It installs no Worker.
func (m *Module) NewNormalizationCleaner(workspaceRoot string) (NormalizationCleaner, error) {
	if m == nil {
		return NormalizationCleaner{}, normalizationcleanup.ErrUnavailable
	}
	tick, close, err := composition.NewNormalizationCleaner(m.pool, workspaceRoot)
	if err != nil {
		return NormalizationCleaner{}, err
	}
	return NormalizationCleaner{Tick: tick, Close: close}, nil
}
