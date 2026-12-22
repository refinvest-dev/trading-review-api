package tradingrecord

import (
	"context"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindSessionDeletion supplies the Record participant of ImportSession deletion
// admission for an existing Workflow transaction.
func (m *Module) BindSessionDeletion(scope *database.Scope) sessiondelete.Admission {
	return deletion.BindSession(m.pool, scope)
}

// LockSessionDeletionMember takes the Auth-owned Member lock for ImportSession
// DELETE in an existing Workflow transaction.
func (m *Module) LockSessionDeletionMember(ctx context.Context, scope *database.Scope, owner, revision int64) error {
	return deletion.LockSessionMember(ctx, m.pool, scope, owner, revision)
}

func (m *Module) BindReprocessingSessionInventory(scope *database.Scope) sessiondelete.CaptureInventory {
	return deletion.BindReprocessingSessionInventory(m.pool, scope)
}

// BindSessionDeletionExecution supplies the Record steps of an admitted
// ImportSession deletion. A Session runs the Book deletion steps over its own
// one-Session workset, so the lease and item types are the Book ones.
func (m *Module) BindSessionDeletionExecution(scope *database.Scope) bookdelete.Execution {
	return deletion.BindSessionExecution(m.pool, scope)
}

// NewSessionDeletionHTTP prepares the isolated ImportSession DELETE handler with
// its own authority client. It mounts no other route.
func NewSessionDeletionHTTP(options OwnerQueryAdmissionOptions, execute sessiondelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewSessionDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}
