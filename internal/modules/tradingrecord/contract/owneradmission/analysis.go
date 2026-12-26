package owneradmission

import "context"

// Member is the current Member authority of a request that passed admission.
type Member struct {
	ID string
	// Revision is the authority revision a write rechecks in its own transaction.
	Revision int64
}

// Authorize admits one operation: the service credential, its user delegation and the current
// Member authority. run is called only for an admitted request, within the request budget, and
// its error is returned as it is.
type Authorize func(ctx context.Context, request Request, run func(context.Context, Member) error) error

// AnalysisAccess is the admission of the ADR-102, ADR-106 and ADR-107 operations. Each has its own scope and
// caller allowlist entry under the Analysis audience.
type AnalysisAccess struct {
	Admit, GetRun, ListRuns, GetReview, GetMetric, ListUnits, GetUnit, ListPairs Authorize
}
