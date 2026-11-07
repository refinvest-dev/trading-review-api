// This fixture must fail Go's nested internal import check.
package analysis

import "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/adapter/postgres"

var _ = postgres.New
