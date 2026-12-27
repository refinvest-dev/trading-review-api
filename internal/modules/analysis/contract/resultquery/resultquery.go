// Package resultquery is the in-process contract of the result reads of ADR-106, ADR-107
// and ADR-108: getTradingReview, getBehaviorMetric, listReviewUnits, getReviewUnit, listExposureChangePairs and
// getReviewUnitEvidence. It is not an HTTP contract or proof of authentication.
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

// The bounds of a page of ReviewUnits, pairs or allocations.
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

// EvidenceQuery reads a page of the allocations of a unit the result names.
type EvidenceQuery struct {
	OwnerID int64
	RunID   string
	UnitID  string
	Page    int64
	Size    int32
}

// EvidencePage is what a unit was made from, down to the rows of the original files. Only Items depends on the page.
type EvidencePage struct {
	RunID      int64
	UnitID     string
	RevisionID string
	// SchemaVersion is the evidence version the Revision was reconstructed with.
	SchemaVersion string
	// Memberships are all of the unit by membership ID, in UTF-16 code unit order.
	Memberships []UnitMembership
	// Direct is the evidence outside the allocations: a position summary, or nil.
	Direct *DirectEvidence
	// Items are allocations by ID, in UTF-16 code unit order, which is not the order of the executions.
	Items []AllocationEvidence
	Page  int64
	Size  int32
	// Total counts allocations.
	Total int64
}

// UnitMembership is what the unit is to one Metric.
type UnitMembership struct {
	MetricID        string
	Role            string
	ExclusionReason *string
}

// AllocationEvidence is one allocation with all of its evidence. An amount that was not published is nil.
type AllocationEvidence struct {
	ID          string
	ExecutionID string
	Action      string
	Quantity    Quantity
	Fee         *Money
	ReportedPnl *Money
	// Records are the execution, its fee and its venue reported PnL, in this order.
	Records []EvidenceRecord
	// Rows are the source rows of the records, each once, by ID in UTF-16 code unit order.
	Rows []SourceRow
}

type DirectEvidence struct {
	Record EvidenceRecord
	Row    SourceRow
}

// EvidenceRecord is a canonical record. A nil value is one its type does not have.
type EvidenceRecord struct {
	ID         string
	Type       string
	OccurredAt *string
	OpenedAt   *string
	ClosedAt   *string
	Price      *Quantity
	RowID      string
}

// SourceRow is the retained and masked snapshot of a row of an original file.
type SourceRow struct {
	ID                   string
	ArtifactID           string
	ArtifactRole         string
	Number               int64
	Hash                 string
	Dialect              string
	MaskingPolicyVersion string
	MaskedTradeID        *string
	MaskedOrderID        *string
	Fields               []SourceField
	CapturedAt           string
	RawDeleted           bool
	RawReparseAvailable  bool
}

type SourceField struct{ Name, Value string }

type (
	GetReview func(context.Context, ReviewQuery) (Review, error)
	GetMetric func(context.Context, MetricQuery) (Metric, error)
	ListUnits func(context.Context, UnitsQuery) (UnitPage, error)
	GetUnit   func(context.Context, UnitQuery) (Unit, error)
	ListPairs func(context.Context, PairsQuery) (PairPage, error)
	// GetUnitEvidence shows all of the evidence of an allocation or fails.
	GetUnitEvidence func(context.Context, EvidenceQuery) (EvidencePage, error)
)
