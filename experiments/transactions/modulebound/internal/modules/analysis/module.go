package analysis

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/internal/application"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

type Module struct{ pool *pgxpool.Pool }

type Bound struct {
	Publication c.Publication
	Deletion    c.Deletion
	Cleanup     c.Cleanup
}

func New(pool *pgxpool.Pool) *Module { return &Module{pool: pool} }

func (m *Module) Bind(scope *txscope.Scope, access rc.Access, control rc.Control) Bound {
	service := application.New(postgres.New(m.pool, scope), access, control)
	return Bound{
		Publication: service,
		Deletion:    service,
		Cleanup:     service,
	}
}
