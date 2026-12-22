// Package testsupport opens the Import store, use case and upload journals to integration tests
// that inject faults or share a fixture with other features. Only tests import it.
package testsupport

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
)

type (
	CreationStore = port.ImportCreationStore
	Service       = application.Service
)

var (
	NewStore               = postgres.New
	NewSessionReader       = postgres.NewSessionReader
	NewRawUploadJournal    = postgres.NewRawUploadJournal
	NewRawCandidateJournal = postgres.NewRawCandidateJournal
	LockMember             = postgres.LockMember
	NewService             = application.New

	ErrNoCreationReceipt = port.ErrNoCreationReceipt
)
