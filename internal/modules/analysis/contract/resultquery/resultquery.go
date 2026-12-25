// Package resultquery is the in-process contract of getTradingReview and getBehaviorMetric (ADR-106). It is
// not an HTTP contract or proof of authentication.
package resultquery

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis result query")
	// ErrNotFound covers a Run that is absent or owned by someone else.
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

type (
	GetReview func(context.Context, ReviewQuery) (Review, error)
	GetMetric func(context.Context, MetricQuery) (Metric, error)
)
