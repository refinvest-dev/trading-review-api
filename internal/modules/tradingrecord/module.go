// Package tradingrecord is the composition entrypoint; business code consumes its small contracts.
package tradingrecord

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	reader "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/persistence/ownerquery"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Module struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Module, error) {
	if pool == nil {
		return nil, ownerquery.ErrUnavailable
	}
	return &Module{pool: pool}, nil
}

// Bind creates a read capability for this Tx only. Scope remains composition/adapter-only.
// A nil/expired/foreign scope fails when used; there is no pool fallback.
func (m *Module) Bind(scope *database.Scope) ownerquery.Queries {
	return service.New(reader.New(m.pool, scope))
}
