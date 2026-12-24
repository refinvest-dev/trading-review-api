package deletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"

type CleanupEffects struct {
	Normalization bookdelete.PurgeNormalization
	// AnalysisRuntime removes what Compute holds for a sent Analysis Run.
	AnalysisRuntime bookdelete.PurgeAnalysisRuntime
	RunCopy         bookdelete.PurgeRunCopy
	SessionCopy     bookdelete.PurgeSessionCopy
	ArtifactCopy    bookdelete.PurgeArtifactCopy
	LegacyCopy      bookdelete.PurgeLegacyCopy
	RawObject       bookdelete.PurgeRawObject
}
