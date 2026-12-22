package tradingrecord

import (
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindBookDeletion supplies the Record participant for an existing Workflow transaction.
func (m *Module) BindBookDeletion(scope *database.Scope) bookdelete.Admission {
	return deletion.BindBook(m.pool, scope)
}

func (m *Module) BindCompletedBookVerification(scope *database.Scope) bookdelete.VerifyCompletedBook {
	return deletion.BindCompletedBookVerification(m.pool, scope)
}

func (m *Module) BindReprocessingBookInventory(scope *database.Scope) bookdelete.CaptureBookInventory {
	return deletion.BindReprocessingBookInventory(m.pool, scope)
}

func (m *Module) BindBookDeletionExecution(scope *database.Scope) bookdelete.Execution {
	return deletion.BindBookExecution(m.pool, scope)
}

type NormalizationDeletionOptions = deletion.NormalizationOptions

func PrepareNormalizationDeletion(options NormalizationDeletionOptions) (bookdelete.PurgeNormalization, func(), error) {
	return deletion.PrepareNormalizationPurge(options)
}

func PrepareRunCopyPurge(root string) (bookdelete.PurgeRunCopy, func(), error) {
	return deletion.PrepareRunCopyPurge(root)
}

func PrepareSessionCopyPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeSessionCopy, func(), error) {
	return deletion.PrepareSessionCopyPurge(coreRoot, goRoot, storageID)
}

func PrepareArtifactCopyPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeArtifactCopy, func(), error) {
	return deletion.PrepareArtifactCopyPurge(coreRoot, goRoot, storageID)
}

func PrepareRawObjectPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeRawObject, func(), error) {
	return deletion.PrepareRawObjectPurge(coreRoot, goRoot, storageID)
}

type LegacyCopyOptions = deletion.LegacyCopyOptions

func PrepareLegacyCopyPurge(options LegacyCopyOptions) (bookdelete.PurgeLegacyCopy, func(), error) {
	return deletion.PrepareLegacyCopyPurge(options)
}

func NewBookDeletionHTTP(admit owneradmission.DeleteBook, timeout time.Duration) (http.Handler, error) {
	return composition.NewBookDeletionHTTP(admit, timeout)
}
