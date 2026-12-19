package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindSessionDeletion supplies the Record participant of ImportSession deletion
// admission for an existing Workflow transaction.
func (m *Module) BindSessionDeletion(scope *database.Scope) sessiondelete.Admission {
	return composition.BindSessionDeletion(m.pool, scope)
}

func (m *Module) BindReprocessingSessionInventory(scope *database.Scope) sessiondelete.CaptureInventory {
	return composition.BindReprocessingSessionInventory(m.pool, scope)
}

// BindSessionDeletionExecution supplies the Record steps of an admitted
// ImportSession deletion. A Session runs the Book deletion steps over its own
// one-Session workset, so the lease and item types are the Book ones.
func (m *Module) BindSessionDeletionExecution(scope *database.Scope) bookdelete.Execution {
	return composition.BindSessionDeletionExecution(m.pool, scope)
}
