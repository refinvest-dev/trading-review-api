package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindBookDeletion supplies the Record participant for an existing Workflow transaction.
func (m *Module) BindBookDeletion(scope *database.Scope) bookdelete.Admission {
	return composition.BindBookDeletion(m.pool, scope)
}

func (m *Module) BindReprocessingBookInventory(scope *database.Scope) bookdelete.CaptureBookInventory {
	return composition.BindReprocessingBookInventory(m.pool, scope)
}
