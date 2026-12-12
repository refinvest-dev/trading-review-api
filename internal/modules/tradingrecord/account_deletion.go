package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func (m *Module) BindAccountDeletion(scope *database.Scope) accountdelete.Admission {
	return composition.BindAccountDeletion(m.pool, scope)
}

func (m *Module) BindAccountDeletionExecution(scope *database.Scope) accountdelete.Execution {
	return composition.BindAccountDeletionExecution(m.pool, scope)
}

func (m *Module) BindAccountBookDependencyVerification(scope *database.Scope) accountdelete.BookDependencyVerification {
	return composition.BindAccountBookDependencyVerification(m.pool, scope)
}

func (m *Module) BindReprocessingAccountInventory(scope *database.Scope) accountdelete.CaptureInventory {
	return composition.BindReprocessingAccountInventory(m.pool, scope)
}
