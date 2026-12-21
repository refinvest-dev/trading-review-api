// Package analyticsrevision reads one published V2 LedgerRevision for Analysis input preparation.
// It is an in-process read capability, not an HTTP contract, authentication or a grant.
//
// A Revision is immutable once published, so the pages of one Revision agree with each other across
// calls. Its owner, its parents and its deletion state can change, so every call checks them again.
package analyticsrevision

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid analytics revision query")
	// ErrNotFound covers a missing or foreign Revision and one whose Account, Book or ImportSession is
	// inactive or being deleted.
	ErrNotFound = errors.New("analytics revision not found")
	// ErrUnsupported is a Revision published without the engine inputs of the V2 result pair.
	ErrUnsupported = errors.New("analytics revision has no engine inputs")
	ErrIntegrity   = errors.New("stored analytics revision is inconsistent")
	ErrUnavailable = errors.New("analytics revision unavailable")
)

// MaxPageSize bounds the rows of one page call.
const MaxPageSize = 1000

// Request names a Revision for a caller whose identity was verified. OwnerID is not a proof of it.
type Request struct{ OwnerID, RevisionID string }

// PageRequest asks for the rows after a key. A page shorter than Size is the last one.
type PageRequest struct {
	Request
	// After is the key of the last row of the previous page; empty starts at the first row.
	After string
	Size  int
}

// Revision is the bounded header of a published Revision. The collections are read in pages.
type Revision struct {
	ID                      string
	CanonicalSchemaVersion  string
	ReviewUnitSchemaVersion string
	LedgerContentHash       string
	ManifestHash            string
	// SupplementHash is the published section hash of the engine inputs.
	SupplementHash string
	// ManifestJSON is the published ReconciliationManifestPayload.
	ManifestJSON []byte
	Capabilities []string
	// Instruments are the terms pinned by the Run that produced the Revision.
	Instruments          []Instrument
	CanonicalRecordCount int64
	ReviewUnitCount      int64
}

type Instrument struct {
	InstrumentID        string
	VenueSymbol         string
	SettlementAsset     string
	QuantityStep        string
	PriceTick           string
	ContractMultiplier  string
	TermsVersion        string
	SettlementPrecision int64
}

// Record is one public canonical record. Its key is RecordID.
type Record struct {
	RecordID string
	// SnapshotID is the source evidence the Revision holds the record under.
	SnapshotID string
	JSON       []byte
}

// SourceReference points to the retained source evidence of one record. Its key is RecordID.
type SourceReference struct {
	RecordID        string
	SnapshotID      string
	CoreArtifactID  string
	SourceRowHash   string
	SourceRowNumber int64
}

// EngineInput is the supplementary row of one review unit. Its key is ReviewUnitID.
type EngineInput struct {
	ReviewUnitID string
	JSON         []byte
}

// Reader returns rows in the stored byte order of their keys.
type Reader interface {
	Revision(context.Context, Request) (Revision, error)
	Records(context.Context, PageRequest) ([]Record, error)
	SourceReferences(context.Context, PageRequest) ([]SourceReference, error)
	EngineInputs(context.Context, PageRequest) ([]EngineInput, error)
}
