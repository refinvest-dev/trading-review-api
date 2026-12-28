package postgres

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/revisionquality"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

type storedFacts struct {
	ID, BookID, SessionID      string
	SessionStatus              *string
	DataPolicyVersion          *string
	RevisionNumber             int64
	InputSetHash               string
	HashSpecificationVersion   string
	ContentHash, ManifestHash  string
	Identity                   storedIdentity
	Normalizer, Reconstruction json.RawMessage
	Observations               []storedObservation
	Capability                 []*string
	RecordCount, UnitCount     *int64
	PublishedAt                time.Time
	Terms                      []storedTerm
	Records, Units             storedValues
}

type storedIdentity struct {
	HashSpecificationVersion string                    `json:"hashSpecificationVersion"`
	TradingBookID            string                    `json:"tradingBookId"`
	SourceImportSessionIDs   []string                  `json:"sourceImportSessionIds"`
	ArtifactsByRole          map[string]storedArtifact `json:"artifactsByRole"`
	SourceTimezone           string                    `json:"sourceTimezone"`
	ReviewTimezone           string                    `json:"reviewTimezone"`
	DeclaredPositionMode     string                    `json:"declaredPositionMode"`
	DeclaredProduct          struct {
		Venue           string `json:"venue"`
		ProductFamily   string `json:"productFamily"`
		SettlementAsset string `json:"settlementAsset"`
	} `json:"declaredProduct"`
}

type storedArtifact struct {
	ID     string `json:"artifactId"`
	SHA256 string `json:"sha256"`
}

type storedObservation struct {
	Role     string     `json:"artifactRole"`
	Earliest *time.Time `json:"earliestObservedAt"`
	Latest   *time.Time `json:"latestObservedAt"`
}

type storedTerm struct {
	InstrumentID       string `json:"instrumentId"`
	VenueSymbol        string `json:"venueSymbol"`
	SettlementAsset    string `json:"settlementAsset"`
	ContractMultiplier string `json:"contractMultiplier"`
	Version            string `json:"instrumentTermsVersion"`
}

// storedValues are the distinct values of one field over Count rows. A row without the field gives a null.
type storedValues struct {
	Count  int64
	Values []*string
}

func decode(raw []byte, quality *string) (port.Stored, error) {
	var row storedFacts
	if json.Unmarshal(raw, &row) != nil {
		return port.Stored{}, ledgerrevision.ErrIntegrity
	}
	if quality == nil {
		// The report is over the limit of this reader, which is no fault of the stored row.
		return port.Stored{}, ledgerrevision.ErrUnavailable
	}

	artifacts, ok := sourceArtifacts(row)
	if !ok || !row.published() || !validVersionSets(row) || !revisionquality.Valid([]byte(*quality)) {
		return port.Stored{}, ledgerrevision.ErrIntegrity
	}
	capability, capabilityOK := texts(row.Capability)
	instruments, instrumentsOK := texts(row.Records.Values)
	statuses, statusesOK := texts(row.Units.Values)
	observations, observationsOK := row.observations()
	if !capabilityOK || !instrumentsOK || !statusesOK || !observationsOK {
		return port.Stored{}, ledgerrevision.ErrIntegrity
	}

	terms := make([]domain.Term, 0, len(row.Terms))
	for _, term := range row.Terms {
		terms = append(terms, domain.Term{
			InstrumentID: term.InstrumentID, VenueSymbol: term.VenueSymbol, SettlementAsset: term.SettlementAsset,
			ContractMultiplier: term.ContractMultiplier, Version: term.Version,
		})
	}
	identity := row.Identity
	return port.Stored{
		Revision: ledgerrevision.Revision{
			ID: row.ID, TradingBookID: row.BookID, SourceImportSessionID: row.SessionID,
			RevisionNumber: row.RevisionNumber, InputSetHash: row.InputSetHash,
			HashSpecificationVersion: row.HashSpecificationVersion, SourceArtifacts: artifacts,
			SourceTimezone: identity.SourceTimezone, ReviewTimezone: identity.ReviewTimezone,
			Product: ledgerrevision.Product{
				Venue: identity.DeclaredProduct.Venue, ProductFamily: identity.DeclaredProduct.ProductFamily,
				PositionMode: identity.DeclaredPositionMode, SettlementAsset: identity.DeclaredProduct.SettlementAsset,
			},
			ContentHash: row.ContentHash, ReconciliationManifestHash: row.ManifestHash,
			CanonicalRecordCount: *row.RecordCount, EpisodeCount: *row.UnitCount,
			NormalizerVersionSet: row.Normalizer, ReconstructionVersionSet: row.Reconstruction,
			DataPolicyVersion: *row.DataPolicyVersion, Capability: capability,
			QualitySummary: json.RawMessage(*quality), PublishedAt: row.PublishedAt.UTC(),
		},
		Observations: observations, UnitStatuses: statuses, RecordInstruments: instruments, Terms: terms,
	}, nil
}

// published checks the row against its Session, its input identity and the rows that belong to it.
func (row storedFacts) published() bool {
	identity := row.Identity
	return ledgerrevision.ValidID(row.ID) && row.RevisionNumber >= 1 &&
		row.SessionStatus != nil && *row.SessionStatus == "ACCEPTED" &&
		row.DataPolicyVersion != nil && *row.DataPolicyVersion != "" &&
		row.HashSpecificationVersion == normalizationrun.InputHashV1 &&
		identity.HashSpecificationVersion == row.HashSpecificationVersion &&
		identity.TradingBookID == row.BookID &&
		len(identity.SourceImportSessionIDs) == 1 && identity.SourceImportSessionIDs[0] == row.SessionID &&
		identity.SourceTimezone != "" && identity.ReviewTimezone != "" &&
		identity.DeclaredProduct.Venue == "BINANCE" && identity.DeclaredProduct.ProductFamily == "LINEAR_PERPETUAL" &&
		identity.DeclaredProduct.SettlementAsset == "USDT" && identity.DeclaredPositionMode == "ONE_WAY" &&
		lowerSHA(row.InputSetHash) && lowerSHA(row.ContentHash) && lowerSHA(row.ManifestHash) &&
		row.RecordCount != nil && *row.RecordCount == row.Records.Count &&
		row.UnitCount != nil && *row.UnitCount == row.Units.Count &&
		!row.PublishedAt.IsZero() && row.PublishedAt.Year() <= 9999
}

func sourceArtifacts(row storedFacts) ([]ledgerrevision.SourceArtifact, bool) {
	roles := []string{rawartifact.TradeHistoryRole, rawartifact.PositionHistoryRole}
	if len(row.Identity.ArtifactsByRole) != len(roles) {
		return nil, false
	}
	artifacts := make([]ledgerrevision.SourceArtifact, 0, len(roles))
	for _, role := range roles {
		artifact := row.Identity.ArtifactsByRole[role]
		if id, err := strconv.ParseInt(artifact.ID, 10, 64); err != nil || id <= 0 || !lowerSHA(artifact.SHA256) {
			return nil, false
		}
		artifacts = append(artifacts, ledgerrevision.SourceArtifact{ID: artifact.ID, Role: role, SHA256: artifact.SHA256})
	}
	return artifacts, true
}

func (row storedFacts) observations() ([]domain.Observation, bool) {
	seen := make(map[string]bool, 2)
	observations := make([]domain.Observation, 0, 2)
	for _, stored := range row.Observations {
		if stored.Role != rawartifact.TradeHistoryRole && stored.Role != rawartifact.PositionHistoryRole ||
			seen[stored.Role] || (stored.Earliest == nil) != (stored.Latest == nil) {
			return nil, false
		}
		seen[stored.Role] = true
		if stored.Earliest != nil {
			observations = append(observations, domain.Observation{Earliest: stored.Earliest.UTC(), Latest: stored.Latest.UTC()})
		}
	}
	return observations, len(seen) == 2
}

// validVersionSets checks the two sets for exactly the public properties, because they are shown as stored.
func validVersionSets(row storedFacts) bool {
	return versionSet(row.Normalizer, "sourceDialectVersionsByArtifactRole",
		func(dialects map[string]string) bool {
			return len(dialects) == 2 && dialects[rawartifact.TradeHistoryRole] != "" &&
				dialects[rawartifact.PositionHistoryRole] != ""
		},
		"adapterVersion", "normalizerVersion", "canonicalSchemaVersion", "implementationDigest", "versionSetHash") &&
		versionSet(row.Reconstruction, "instrumentTermsVersionByInstrument",
			func(terms map[string]string) bool { return terms != nil },
			"reconstructionPolicyVersion", "reconciliationVersion", "reviewUnitSchemaVersion", "evidenceSchemaVersion",
			"implementationDigest", "versionSetHash")
}

func versionSet(raw []byte, mapping string, valid func(map[string]string) bool, names ...string) bool {
	fields, err := strictjson.Object(raw, append([]string{mapping}, names...)...)
	if err != nil {
		return false
	}
	for _, name := range names {
		var value string
		if json.Unmarshal(fields[name], &value) != nil || value == "" ||
			name == "versionSetHash" && !lowerSHA(value) {
			return false
		}
	}

	var versions map[string]string
	if json.Unmarshal(fields[mapping], &versions) != nil || !valid(versions) {
		return false
	}
	for key, version := range versions {
		if key == "" || version == "" {
			return false
		}
	}
	return true
}

func texts(values []*string) ([]string, bool) {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == nil || *value == "" {
			return nil, false
		}
		out = append(out, *value)
	}
	return out, values != nil
}

func lowerSHA(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := range len(value) {
		if c := value[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
