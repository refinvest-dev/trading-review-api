// Package analysis exposes the Analysis module's composition boundary.
package analysis

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Module struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Module, error) {
	if pool == nil {
		return nil, bookdelete.ErrUnavailable
	}

	return &Module{pool: pool}, nil
}

func (m *Module) BindBookInventory(scope *database.Scope) bookdelete.CaptureBookInventory {
	return composition.BindBookInventory(m.pool, scope)
}

func (m *Module) BindAccountInventory(scope *database.Scope) accountdelete.CaptureInventory {
	return composition.BindAccountInventory(m.pool, scope)
}

func (m *Module) BindSessionInventory(scope *database.Scope) sessiondelete.CaptureInventory {
	return composition.BindSessionInventory(m.pool, scope)
}

func (m *Module) BindEmptySessionDeletion(scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return composition.BindEmptySessionDeletion(m.pool, scope)
}

func (m *Module) BindEmptyAccountDeletion(scope *database.Scope) accountdelete.VerifyEmptyAnalysis {
	return composition.BindEmptyAccountDeletion(m.pool, scope)
}

func (m *Module) BindEmptyBookDeletion(scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return composition.BindEmptyBookDeletion(m.pool, scope)
}

func (m *Module) BindCompletedBookVerification(scope *database.Scope) bookdelete.VerifyCompletedBook {
	return composition.BindCompletedBookVerification(m.pool, scope)
}
