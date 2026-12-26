// Package resultquery is the in-process contract of the result reads of ADR-106 and ADR-107:
// getTradingReview, getBehaviorMetric, listReviewUnits, getReviewUnit and listExposureChangePairs. It is not an HTTP contract or proof of authentication.
package resultquery

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis result query")
	// ErrNotFound covers a Run that is absent or owned by someone else, and a unit its result does not name.
	ErrNotFound = errors.New("analysis result not found")
	// ErrDeleted is an owned Run whose ImportSession, Book or Account is being deleted, is deleted or is inactive.
	ErrDeleted = errors.New("analysis result is deleted or its parent is inactive")
	// ErrNotReady is a Run that has not ended, and ErrFailed one that ended without a result.
	ErrNotReady    = errors.New("analysis result is not ready")
	ErrFailed      = errors.New("analysis failed without a result")
	ErrIntegrity   = errors.New("stored analysis result is inconsistent")
	ErrUnavailable = errors.New("analysis result query unavailable")
)

// MembershipPreview is how many memberships a Metric shows. Its total counts all of them.
const MembershipPreview = 20

// The bounds of a page of ReviewUnits or pairs.
const (
	MaxPage     = 1<<31 - 1
	MaxPageSize = 100
)

// ReviewQuery is a request of a caller whose identity was verified. OwnerID is not a proof of it.
type ReviewQuery struct {
	OwnerID int64
	RunID   string
}

type MetricQuery struct {
	OwnerID  int64
	RunID    string
	MetricID string
}

// Review is the published result of a COMPLETED Run with the facts of the Revision it analysed.
type Review struct {
	RunID              int64
	RevisionID         string
	ResultHash         string
	EvidenceHash       string
	VersionSet         json.RawMessage
	AnalysisConfig     json.RawMessage
	AnalysisConfigHash string
	Basis              Basis
	CapabilitySnapshot []string
	QualitySummary     json.RawMessage
	// Metrics are all Metrics of the result, by ID ascending.
	Metrics     []Metric
	PublishedAt time.Time
}

// Basis is what the analysis config fixes for every number of a result.
type Basis struct {
	// Period keeps the canonical spelling the config was hashed with.
	Period           json.RawMessage
	FundingTreatment string
	OutcomeBasis     string
}

type Metric struct {
	RunID int64
	// ResultHash is of the whole result and not of the Metric.
	ResultHash         string
	Basis              Basis
	CapabilitySnapshot []string

	// ID is also the definition ID.
	ID                   string
	DefinitionVersion    string
	Status               string
	FindingEligibility   string
	RequiredCapabilities []string
	PopulationCount      int64
	EligibleCount        int64
	ExcludedCount        int64
	ExcludedReasonCounts map[string]int64
	// Values are the bytes Compute calculated. No number of them is read here.
	Values      json.RawMessage
	Memberships Memberships
}

type Memberships struct {
	Total int64
	// Items are the first MembershipPreview by membership ID, in UTF-16 code unit order.
	Items []Membership
}

type Membership struct {
	ReviewUnitID string
	Role         string
	// ExclusionReason is set only for an EXCLUDED membership.
	ExclusionReason *string
}

// UnitsQuery lists the units a result names. Without a filter they are those of its outcome classifications. With
// one they are those of the memberships that have the Metric and the Role, of which an empty one is any.
type UnitsQuery struct {
	OwnerID  int64
	RunID    string
	MetricID string
	Role     string
	Page     int64
	Size     int32
}

type UnitQuery struct {
	OwnerID int64
	RunID   string
	UnitID  string
}

// UnitPage is ordered by unit ID, in UTF-16 code unit order. Total counts units and not memberships.
type UnitPage struct {
	RunID int64
	Items []Unit
	Page  int64
	Size  int32
	Total int64
}

// Unit is a ReviewUnit of the analysed Revision with its stored texts. Its outcome is the one of the unit and not a
// classification of the result. A nil value is one the unit does not have, which is not zero.
type Unit struct {
	RunID                 int64
	ID                    string
	Type                  string
	InstrumentID          string
	Direction             string
	OpenedAt              *string
	ClosedAt              *string
	InitialQuantity       *Quantity
	InitialNotional       *Money
	NetTradingPnl         *Money
	OutcomeClassification string
	ReconstructionStatus  string
	ReconciliationStatus  string
	Capability            []string
	ExclusionReasons      []string
}

type Quantity struct {
	Value       string
	SourceScale int64
}

type Money struct {
	Amount      string
	Currency    string
	SourceScale int64
}

// PairsQuery lists the pairs of the exposure Metric. No other Metric has any.
type PairsQuery struct {
	OwnerID  int64
	RunID    string
	MetricID string
	Page     int64
	Size     int32
}

// PairPage is ordered by loss ID, entry ID and currency, in UTF-16 code unit order, and not by time. Total is the
// pairCount of the Metric.
type PairPage struct {
	RunID int64
	Items []Pair
	Page  int64
	Size  int32
	Total int64
}

// Pair is a loss and the entry after it with the bytes Compute calculated. No number of it is read here. How many
// earlier trades it was compared with is in it, and which ones is not.
type Pair struct {
	LossID   string
	EntryID  string
	Currency string
	JSON     json.RawMessage
}

type (
	GetReview func(context.Context, ReviewQuery) (Review, error)
	GetMetric func(context.Context, MetricQuery) (Metric, error)
	ListUnits func(context.Context, UnitsQuery) (UnitPage, error)
	GetUnit   func(context.Context, UnitQuery) (Unit, error)
	ListPairs func(context.Context, PairsQuery) (PairPage, error)
)
