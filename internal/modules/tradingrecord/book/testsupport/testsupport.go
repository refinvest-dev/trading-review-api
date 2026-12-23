// Package testsupport opens the Book creation store and use case to integration tests
// that inject faults inside the transaction. Only tests import it.
package testsupport

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/port"
)

type (
	AccountParent = domain.AccountParent
	Book          = domain.Book
	Service       = application.Service
	Store         = postgres.Store
	CreationStore = port.BookCreationStore
	CreationClaim = port.BookCreationClaim
)

var (
	NewService = application.New
	NewStore   = postgres.New
)
