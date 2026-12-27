// Package port is what the result queries need from storage inside one snapshot.
package port

import (
	"context"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

// Metric is one stored Metric. Projection is the canonical JSON of its public values.
type Metric struct {
	ID          string
	Projection  string
	Memberships contract.Memberships
}

// UnitSet selects units of a result. An empty MetricID or Role does not narrow the memberships; both empty select
// the units of the outcome classifications.
type UnitSet struct{ MetricID, Role string }

// PairPage is one page of the pairs of a Metric in their order. Projection is that of the Metric and empty when it
// is not stored. Total is how many pairs are stored.
type PairPage struct {
	Projection string
	Total      int64
	Pairs      []string
}

// Reader is bound to one query transaction.
type Reader interface {
	// RequireSnapshot refuses a transaction whose statements would not see one snapshot.
	RequireSnapshot(ctx context.Context) error
	// FindByID is the owner's Run. found is false when it is absent or owned by someone else.
	FindByID(ctx context.Context, ownerID, runID int64) (run domain.Run, found bool, err error)
	// PublishedResultByRunID does not find a result that is not published yet.
	PublishedResultByRunID(ctx context.Context, runID int64) (result domain.PublishedResult, found bool, err error)
	// MetricsByIDs are ordered by ID and leave out those that are not stored.
	MetricsByIDs(ctx context.Context, runID int64, metricIDs []string) ([]Metric, error)
	// UnitIDs is one page of the set in its order, and how many units the whole set has.
	UnitIDs(ctx context.Context, runID int64, set UnitSet, offset int64, limit int32) (ids []string, total int64, err error)
	// NamesUnit reports whether an outcome classification or a membership of the result names the unit.
	NamesUnit(ctx context.Context, runID int64, unitID string) (bool, error)
	// UnitMemberships are all of the unit in the order of their IDs.
	UnitMemberships(ctx context.Context, runID int64, unitID string) ([]contract.UnitMembership, error)
	PairPage(ctx context.Context, runID int64, metricID string, offset int64, limit int32) (PairPage, error)
}

// Record is what the owner of the Revision answers in the same snapshot.
type Record struct {
	Access analysisaccess.Access
	Review analysisreview.Reader
}

// Tx runs one query transaction.
type Tx func(context.Context, func(context.Context, Reader, Record) error) error
