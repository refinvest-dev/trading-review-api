package tradingrecord

import (
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindBookDeletion supplies the Record participant for an existing Workflow transaction.
func (m *Module) BindBookDeletion(scope *database.Scope) bookdelete.Admission {
	return composition.BindBookDeletion(m.pool, scope)
}

func (m *Module) BindCompletedBookVerification(scope *database.Scope) bookdelete.VerifyCompletedBook {
	return composition.BindCompletedBookVerification(m.pool, scope)
}

func (m *Module) BindReprocessingBookInventory(scope *database.Scope) bookdelete.CaptureBookInventory {
	return composition.BindReprocessingBookInventory(m.pool, scope)
}

func (m *Module) BindBookDeletionExecution(scope *database.Scope) bookdelete.Execution {
	return composition.BindBookDeletionExecution(m.pool, scope)
}

type NormalizationDeletionOptions = composition.NormalizationDeletionOptions

func PrepareNormalizationDeletion(options NormalizationDeletionOptions) (bookdelete.PurgeNormalization, func(), error) {
	return composition.PrepareNormalizationDeletion(options)
}

func PrepareRunCopyPurge(root string) (bookdelete.PurgeRunCopy, func(), error) {
	return composition.PrepareRunCopyPurge(root)
}

func PrepareSessionCopyPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeSessionCopy, func(), error) {
	return composition.PrepareSessionCopyPurge(coreRoot, goRoot, storageID)
}

func PrepareArtifactCopyPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeArtifactCopy, func(), error) {
	return composition.PrepareArtifactCopyPurge(coreRoot, goRoot, storageID)
}

func PrepareRawObjectPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeRawObject, func(), error) {
	return composition.PrepareRawObjectPurge(coreRoot, goRoot, storageID)
}

type LegacyCopyOptions = composition.LegacyCopyOptions

func PrepareLegacyCopyPurge(options LegacyCopyOptions) (bookdelete.PurgeLegacyCopy, func(), error) {
	return composition.PrepareLegacyCopyPurge(options)
}

func NewBookDeletionHTTP(admit owneradmission.DeleteBook, timeout time.Duration) (http.Handler, error) {
	return composition.NewBookDeletionHTTP(admit, timeout)
}
