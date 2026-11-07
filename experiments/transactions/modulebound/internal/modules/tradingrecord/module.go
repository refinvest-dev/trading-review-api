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
}

func New(pool *pgxpool.Pool) *Module { return &Module{pool: pool} }
func (m *Module) Bind(scope *txscope.Scope) Bound {
	service := application.New(postgres.New(m.pool, scope))
	return Bound{Access: service, Control: service, Publication: service, Deletion: service, Raw: service}
}
