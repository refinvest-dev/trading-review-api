// Package testsupport opens the Account creation store and use case to integration tests
// that inject faults inside the transaction. Only tests import it.
package testsupport

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/port"
)

type (
	Account       = domain.Account
	Service       = application.Service
	Store         = postgres.Store
	CreationStore = port.AccountCreationStore
	CreationClaim = port.AccountCreationClaim
)

var (
	NewService = application.New
	NewStore   = postgres.New
)
