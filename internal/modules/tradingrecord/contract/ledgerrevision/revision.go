// Package ledgerrevision defines the in-process read contract of published LedgerRevisions (ADR-103).
package ledgerrevision

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const (
	MaxPage     = 1<<31 - 1
	MaxPageSize = 100
)

var (
	ErrInvalidArgument = errors.New("invalid ledger revision query input")
	ErrNotFound        = errors.New("ledger revision scope not found")
	ErrDeleted         = errors.New("ledger revision scope unavailable")
	ErrIntegrity       = errors.New("ledger revision state inconsistent")
	ErrUnavailable     = errors.New("ledger revision query unavailable")
)

// Query and ListQuery take OwnerID from a caller that has checked current Member authority.
type Query struct {
	OwnerID    string
	RevisionID string
}

type ListQuery struct {
	OwnerID string
	BookID  string
	// Page and Size are normalized by the caller before invoking the Query.
	Page int64
	Size int32
}

type Get func(context.Context, Query) (Revision, error)

type List func(context.Context, ListQuery) (Page, error)

type Page struct {
	Items []Revision
	Page  int64
	Size  int32
	Total int64
}

// Revision holds only values that were fixed when the Revision was published. Transport adapters map it to
// their DTOs.
type Revision struct {
	ID, TradingBookID          string
	SourceImportSessionID      string
	RevisionNumber             int64
	InputSetHash               string
	HashSpecificationVersion   string
	SourceArtifacts            []SourceArtifact
	SourceTimezone             string
	ReviewTimezone             string
	Product                    Product
	ContentHash                string
	ReconciliationManifestHash string
	Coverage                   Coverage
	CoverageCompleteness       string
	CanonicalRecordCount       int64
	EpisodeCount               int64
	Instruments                []Instrument
	NormalizerVersionSet       json.RawMessage
	ReconstructionVersionSet   json.RawMessage
	DataPolicyVersion          string
	Capability                 []string
	QualitySummary             json.RawMessage
	PublishedAt                time.Time
}

type SourceArtifact struct{ ID, Role, SHA256 string }

type Product struct{ Venue, ProductFamily, PositionMode, SettlementAsset string }

// Coverage is the half-open range that both source files were observed in. It proves no complete history.
type Coverage struct{ StartInclusive, EndExclusive time.Time }

type Instrument struct{ ID, VenueSymbol, SettlementAsset, ContractMultiplier, TermsVersion string }

// ValidID accepts the lowercase 8-4-4-4-12 form of a UUID, which is the only form of a Revision ID.
func ValidID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
