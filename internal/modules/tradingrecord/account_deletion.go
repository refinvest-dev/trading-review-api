package tradingrecord

import (
	"context"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"net/http"
)

// NewAccountDeletionHTTP prepares the isolated Account DELETE with the proposed
// authority profile. The caller drains requests before closing the authority client.
func NewAccountDeletionHTTP(options OwnerQueryAdmissionOptions, execute accountdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewAccountDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}

func (m *Module) LockAccountDeletionMember(ctx context.Context, scope *database.Scope, owner, revision int64) error {
	return deletion.LockAccountMember(ctx, m.pool, scope, owner, revision)
}

func (m *Module) BindAccountDeletion(scope *database.Scope) accountdelete.Admission {
	return deletion.BindAccount(m.pool, scope)
}

func (m *Module) BindAccountDeletionExecution(scope *database.Scope) accountdelete.Execution {
	return deletion.BindAccountExecution(m.pool, scope)
}

func (m *Module) BindAccountBookDependencyVerification(scope *database.Scope) accountdelete.BookDependencyVerification {
	return deletion.BindAccountBookDependencyVerification(m.pool, scope)
}

func (m *Module) BindReprocessingAccountInventory(scope *database.Scope) accountdelete.CaptureInventory {
	return deletion.BindReprocessingAccountInventory(m.pool, scope)
}
