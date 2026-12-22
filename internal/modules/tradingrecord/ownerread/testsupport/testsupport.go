// Package testsupport opens the owner read adapter and list use cases to integration tests
// that control the transaction around a read. Only tests import it.
package testsupport

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

type (
	Reader            = postgres.Reader
	AccountListReader = port.AccountListReader
	BookListReader    = port.BookListReader
)

var (
	NewReader        = postgres.New
	NewAccountLister = account.NewLister
	NewBookLister    = book.NewLister
)
