// Package analysisreview is what Analysis shows of the published Revision a Run analysed (ADR-106). It is an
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

// Reader does not judge the access to the Book or ImportSession of a Revision; analysisaccess does.
type Reader interface {
	Revision(ctx context.Context, ownerID int64, revisionID string) (Revision, error)
	// Capability reads only that fact of the Revision.
	Capability(ctx context.Context, ownerID int64, revisionID string) ([]string, error)
	// ReviewUnits are in the order of ids. One the Revision of the owner does not have is left out.
	ReviewUnits(ctx context.Context, ownerID int64, revisionID string, ids []string) ([]ReviewUnit, error)
}
