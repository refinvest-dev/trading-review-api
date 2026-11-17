// Package tradingrecord assembles the fixture module; it owns no workflow logic.
package tradingrecord

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/application"
)

type Module struct{ pool *pgxpool.Pool }

type Bound struct {
	Access      c.Access
	Control     c.Control
	Publication c.Publication
	Deletion    c.Deletion
	Raw         c.Raw
	Importing   c.Importing
	Dispatch    c.Dispatch
	Execution   c.Execution
	Inventory   c.Inventory
}

func New(pool *pgxpool.Pool) *Module { return &Module{pool: pool} }

func (m *Module) Bind(scope *txscope.Scope) Bound {
	store := postgres.New(m.pool, scope)
	service := application.New(store)
	execution := application.NewExecution(store, service)
	return Bound{
		Access:      service,
		Control:     service,
		Publication: service,
		Deletion:    service,
		Raw:         service,
		Importing:   execution,
		Dispatch:    execution,
		Execution:   execution,
		Inventory:   execution,
	}
}
