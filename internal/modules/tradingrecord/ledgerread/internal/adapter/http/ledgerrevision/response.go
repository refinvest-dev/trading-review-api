package ledgerrevision

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
)

type revisionResponse struct {
	ID                         string               `json:"id"`
	BookID                     string               `json:"tradingBookId"`
	RevisionNumber             int64                `json:"revisionNumber"`
	InputSetHash               string               `json:"inputSetHash"`
	HashSpecificationVersion   string               `json:"hashSpecificationVersion"`
	SourceArtifacts            []artifactResponse   `json:"sourceArtifacts"`
	SourceTimezone             string               `json:"sourceTimezone"`
	ReviewTimezone             string               `json:"reviewTimezone"`
	DeclaredPositionMode       string               `json:"declaredPositionMode"`
	ProductDeclaration         productResponse      `json:"productDeclaration"`
	ContentHash                string               `json:"contentHash"`
	SourceImportSessionIDs     []string             `json:"sourceImportSessionIds"`
	Coverage                   coverageResponse     `json:"coverage"`
	CoverageCompleteness       string               `json:"coverageCompleteness"`
	CanonicalRecordCount       int64                `json:"canonicalRecordCount"`
	EpisodeCount               int64                `json:"episodeCount"`
	InstrumentDescriptors      []instrumentResponse `json:"instrumentDescriptors"`
	NormalizerVersionSet       json.RawMessage      `json:"normalizerVersionSet"`
	ReconstructionVersionSet   json.RawMessage      `json:"reconstructionVersionSet"`
	DataPolicyVersion          string               `json:"dataPolicyVersion"`
	ReconciliationManifestHash string               `json:"reconciliationManifestHash"`
	Capability                 []string             `json:"capability"`
	QualitySummary             json.RawMessage      `json:"qualitySummary"`
	ParentLedgerRevisionIDs    []string             `json:"parentLedgerRevisionIds"`
	Lineage                    *struct{}            `json:"lineage"`
	CreatedAt                  time.Time            `json:"createdAt"`
	PublishedAt                time.Time            `json:"publishedAt"`
}

type artifactResponse struct {
	ID     string `json:"artifactId"`
	Role   string `json:"role"`
	SHA256 string `json:"sha256"`
}

type productResponse struct {
	Venue           string `json:"venue"`
	ProductFamily   string `json:"productFamily"`
	PositionMode    string `json:"positionMode"`
	SettlementAsset string `json:"settlementAsset"`
}

type coverageResponse struct {
	StartInclusive time.Time `json:"startInclusive"`
	EndExclusive   time.Time `json:"endExclusive"`
}

type instrumentResponse struct {
	ID                 string `json:"instrumentId"`
	Venue              string `json:"venue"`
	VenueSymbol        string `json:"venueSymbol"`
	ProductFamily      string `json:"productFamily"`
	SettlementAsset    string `json:"settlementAsset"`
	ContractMultiplier string `json:"contractMultiplier"`
	TermsVersion       string `json:"instrumentTermsVersion"`
}

func encodeRevision(revision query.Revision) ([]byte, error) {
	dto := revisionResponse{
		ID: revision.ID, BookID: revision.TradingBookID, RevisionNumber: revision.RevisionNumber,
		InputSetHash: revision.InputSetHash, HashSpecificationVersion: revision.HashSpecificationVersion,
		SourceArtifacts: make([]artifactResponse, 0, len(revision.SourceArtifacts)),
		SourceTimezone:  revision.SourceTimezone, ReviewTimezone: revision.ReviewTimezone,
		DeclaredPositionMode: revision.Product.PositionMode,
		ProductDeclaration: productResponse{
			Venue: revision.Product.Venue, ProductFamily: revision.Product.ProductFamily,
			PositionMode: revision.Product.PositionMode, SettlementAsset: revision.Product.SettlementAsset,
		},
		ContentHash: revision.ContentHash, SourceImportSessionIDs: []string{revision.SourceImportSessionID},
		Coverage: coverageResponse{
			StartInclusive: revision.Coverage.StartInclusive.UTC(), EndExclusive: revision.Coverage.EndExclusive.UTC(),
		},
		CoverageCompleteness: revision.CoverageCompleteness,
		CanonicalRecordCount: revision.CanonicalRecordCount, EpisodeCount: revision.EpisodeCount,
		InstrumentDescriptors: make([]instrumentResponse, 0, len(revision.Instruments)),
		NormalizerVersionSet:  revision.NormalizerVersionSet, ReconstructionVersionSet: revision.ReconstructionVersionSet,
		DataPolicyVersion: revision.DataPolicyVersion, ReconciliationManifestHash: revision.ReconciliationManifestHash,
		Capability: append([]string{}, revision.Capability...), QualitySummary: revision.QualitySummary,
		// No parent or lineage is stored. The only creation time is the one of the publication.
		ParentLedgerRevisionIDs: []string{}, CreatedAt: revision.PublishedAt.UTC(), PublishedAt: revision.PublishedAt.UTC(),
	}
	for _, artifact := range revision.SourceArtifacts {
		dto.SourceArtifacts = append(dto.SourceArtifacts, artifactResponse{ID: artifact.ID, Role: artifact.Role, SHA256: artifact.SHA256})
	}
	for _, instrument := range revision.Instruments {
		dto.InstrumentDescriptors = append(dto.InstrumentDescriptors, instrumentResponse{
			ID: instrument.ID, Venue: revision.Product.Venue, VenueSymbol: instrument.VenueSymbol,
			ProductFamily: revision.Product.ProductFamily, SettlementAsset: instrument.SettlementAsset,
			ContractMultiplier: instrument.ContractMultiplier, TermsVersion: instrument.TermsVersion,
		})
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	// The body is application/json with nosniff. HTML escaping could multiply the size of a quality report.
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(dto); err != nil {
		return nil, query.ErrIntegrity
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// encodePage prepares every item before the status is written, so that a page over the limit or a broken item
// refuses the whole response. The chunks stay apart to avoid a second copy of a large page.
func encodePage(ctx context.Context, page query.Page, book string, limit int) ([][]byte, int, error) {
	start, separator := []byte(`{"items":[`), []byte(",")
	tail := fmt.Appendf(nil, `],"page":%d,"size":%d,"total":%d}`, page.Page, page.Size, page.Total)
	chunks := [][]byte{start}
	length := len(start) + len(tail)
	for i, item := range page.Items {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		if item.TradingBookID != book {
			return nil, 0, query.ErrIntegrity
		}

		body, err := encodeRevision(item)
		if err != nil {
			return nil, 0, err
		}
		if i > 0 {
			chunks = append(chunks, separator)
			length++
		}
		chunks = append(chunks, body)
		if length += len(body); length > limit {
			return nil, 0, query.ErrUnavailable
		}
	}
	if length > limit {
		return nil, 0, query.ErrUnavailable
	}

	return append(chunks, tail), length, nil
}
