// Package analysisreview is what Analysis shows of the published Revision a Run analysed (ADR-106, ADR-108). It is an
// in-process capability bound to the caller's read transaction, not an HTTP contract or proof of authentication.
package analysisreview

import (
	"context"
	"encoding/json"
	"errors"
)

var (
	// ErrNotFound covers a Revision that is absent or owned by someone else.
	ErrNotFound  = errors.New("analysed revision not found")
	ErrIntegrity = errors.New("stored revision facts are inconsistent")
)

// Revision holds facts that never change after the Revision was published.
type Revision struct {
	Capability []string
	// QualitySummary is the public TradingQualityReport. It grows with the validation issues of the import.
	QualitySummary json.RawMessage
}

// ReviewUnit is a published ReviewUnit without its allocations. Its texts are the stored ones; a nil value is one
// the reconstruction did not have, which is not zero.
type ReviewUnit struct {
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

// Quantity and Money keep the decimal as text, so that no digit is lost.
type Quantity struct {
	Value       string
	SourceScale int64
}

type Money struct {
	Amount      string
	Currency    string
	SourceScale int64
}

// EvidenceQuery names a page of the allocations of a unit.
type EvidenceQuery struct {
	UnitID string
	Offset int64
	Limit  int32
}

// UnitEvidence is what a unit was made from: its allocations and the record that belongs to none of them.
type UnitEvidence struct {
	// SchemaVersion is the evidence version the Revision was reconstructed with.
	SchemaVersion string
	// Allocations are a page of them by ID, in UTF-16 code unit order, which is not the order of the executions.
	Allocations []AllocationEvidence
	// Total counts all allocations of the unit.
	Total int64
	// Direct is a position summary. Most units have none.
	Direct *DirectEvidence
}

// AllocationEvidence is one allocation with all of its evidence.
type AllocationEvidence struct {
	ID string
	// ExecutionID is the record of the execution the allocation takes from.
	ExecutionID string
	Action      string
	Quantity    Quantity
	Fee         *Money
	ReportedPnl *Money
	// Records are the execution, its fee and its venue reported PnL, in this order.
	Records []Record
	// Rows are the source rows of the records, each once, by ID in UTF-16 code unit order.
	Rows []SourceRow
}

type DirectEvidence struct {
	Record Record
	Row    SourceRow
}

// Record is a canonical record. A nil value is one its type does not have.
type Record struct {
	ID         string
	Type       string
	OccurredAt *string
	OpenedAt   *string
	ClosedAt   *string
	Price      *Quantity
	// RowID is the source row the Revision holds the record under.
	RowID string
}

// SourceRow is the retained and masked snapshot of a row of an original file. It stays when the file is deleted.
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
	// RawDeleted is true once the deletion of the original file has ended.
	RawDeleted bool
	// RawReparseAvailable is the one the ImportSession shows of the file.
	RawReparseAvailable bool
}

type SourceField struct{ Name, Value string }

// Reader does not judge the access to the Book or ImportSession of a Revision; analysisaccess does.
type Reader interface {
	Revision(ctx context.Context, ownerID int64, revisionID string) (Revision, error)
	// Capability reads only that fact of the Revision.
	Capability(ctx context.Context, ownerID int64, revisionID string) ([]string, error)
	// ReviewUnits are in the order of ids. One the Revision of the owner does not have is left out.
	ReviewUnits(ctx context.Context, ownerID int64, revisionID string, ids []string) ([]ReviewUnit, error)
	// UnitEvidence fails with ErrIntegrity rather than leave out evidence that is not stored.
	UnitEvidence(ctx context.Context, ownerID int64, revisionID string, query EvidenceQuery) (UnitEvidence, error)
}
