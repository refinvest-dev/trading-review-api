package analysis_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// vector is the fixed Analytics Input Identity vector of testdata.
type vector struct {
	Config       json.RawMessage `json:"analysisConfig"`
	ConfigHash   string          `json:"expectedAnalysisConfigHash"`
	InputHash    string          `json:"expectedInputHash"`
	Identity     identity        `json:"inputIdentity"`
	ArtifactData struct {
		Ledger   ledger          `json:"ledgerRevisionContent"`
		Manifest json.RawMessage `json:"reconciliationManifest"`
	} `json:"artifactSamples"`
}

type identity struct {
	LedgerRevisionContent struct {
		ByteSize int64  `json:"byteSize"`
		SHA256   string `json:"sha256"`
	} `json:"ledgerRevisionContent"`
	ReconciliationManifest struct {
		ByteSize     int64  `json:"byteSize"`
		SHA256       string `json:"sha256"`
		ManifestHash string `json:"manifestHash"`
	} `json:"reconciliationManifest"`
	LedgerContentHash  string          `json:"ledgerContentHash"`
	TargetVersionSet   json.RawMessage `json:"targetVersionSet"`
	CapabilitySnapshot []string        `json:"capabilitySnapshot"`
}

type ledger struct {
	LedgerRevisionID        string                              `json:"ledgerRevisionId"`
	CanonicalSchemaVersion  string                              `json:"canonicalSchemaVersion"`
	ReviewUnitSchemaVersion string                              `json:"reviewUnitSchemaVersion"`
	Instruments             []map[string]any                    `json:"instrumentDescriptors"`
	Records                 []json.RawMessage                   `json:"canonicalRecords"`
	References              []analyticsrevision.SourceReference `json:"sourceEvidenceReferences"`
	EngineInputs            []json.RawMessage                   `json:"reviewUnitEngineInputs"`
}

// published serves the vector's samples as one Revision with one page per collection.
type published struct {
	header     analyticsrevision.Revision
	records    []analyticsrevision.Record
	references []analyticsrevision.SourceReference
	inputs     []analyticsrevision.EngineInput
}

func (p published) Revision(context.Context, analyticsrevision.Request) (analyticsrevision.Revision, error) {
	return p.header, nil
}

func (p published) Records(_ context.Context, r analyticsrevision.PageRequest) ([]analyticsrevision.Record, error) {
	if r.After != "" {
		return nil, nil
	}
	return p.records, nil
}

func (p published) SourceReferences(_ context.Context, r analyticsrevision.PageRequest) (
	[]analyticsrevision.SourceReference, error,
) {
	if r.After != "" {
		return nil, nil
	}
	return p.references, nil
}

func (p published) EngineInputs(_ context.Context, r analyticsrevision.PageRequest) (
	[]analyticsrevision.EngineInput, error,
) {
	if r.After != "" {
		return nil, nil
	}
	return p.inputs, nil
}

func load(t *testing.T) (vector, published, analyticsinput.Command) {
	t.Helper()
	raw, err := os.ReadFile("testdata/input-identity-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	sample := v.ArtifactData.Ledger

	p := published{header: analyticsrevision.Revision{
		ID: sample.LedgerRevisionID, CanonicalSchemaVersion: sample.CanonicalSchemaVersion,
		ReviewUnitSchemaVersion: sample.ReviewUnitSchemaVersion,
		LedgerContentHash:       v.Identity.LedgerContentHash,
		ManifestHash:            v.Identity.ReconciliationManifest.ManifestHash,
		ManifestJSON:            v.ArtifactData.Manifest, Capabilities: v.Identity.CapabilitySnapshot,
		CanonicalRecordCount: int64(len(sample.Records)), ReviewUnitCount: int64(len(sample.EngineInputs)),
	}, references: sample.References}
	for _, term := range sample.Instruments {
		p.header.Instruments = append(p.header.Instruments, analyticsrevision.Instrument{
			InstrumentID: term["instrumentId"].(string), VenueSymbol: term["venueSymbol"].(string),
			SettlementAsset: term["settlementAsset"].(string), QuantityStep: term["quantityStep"].(string),
			PriceTick: term["priceTick"].(string), ContractMultiplier: term["contractMultiplier"].(string),
			TermsVersion:        term["instrumentTermsVersion"].(string),
			SettlementPrecision: int64(term["settlementPrecision"].(float64)),
		})
	}
	for _, body := range sample.Records {
		var key struct {
			RecordID   string `json:"recordId"`
			SnapshotID string `json:"sourceEvidenceSnapshotId"`
		}
		if err := json.Unmarshal(body, &key); err != nil {
			t.Fatal(err)
		}
		p.records = append(p.records, analyticsrevision.Record{
			RecordID: key.RecordID, SnapshotID: key.SnapshotID, JSON: body,
		})
	}
	var rows []any
	for _, body := range sample.EngineInputs {
		decoded, err := canonicaljson.Decode(string(body))
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, decoded)
		p.inputs = append(p.inputs, analyticsrevision.EngineInput{
			ReviewUnitID: decoded.(map[string]any)["reviewUnitId"].(string), JSON: body,
		})
	}
	// The vector carries no section hash: it is a value the Revision keeps, not one of the identity.
	p.header.SupplementHash, err = canonicaljson.Hash(map[string]any{
		"schemaVersion": "TRADING_ANALYTICS_INPUT_SUPPLEMENT_V1", "reviewUnitEngineInputs": rows,
	})
	if err != nil {
		t.Fatal(err)
	}

	return v, p, analyticsinput.Command{
		OwnerID: "1", RevisionID: sample.LedgerRevisionID,
		LedgerReferenceID: "ledger-ref-v1", ManifestReferenceID: "manifest-ref-v1",
		AnalysisConfigJSON: v.Config, TargetVersionSetJSON: v.Identity.TargetVersionSet,
	}
}

func builder(t *testing.T, reader analyticsrevision.Reader) analyticsinput.Build {
	t.Helper()
	build, err := analysis.NewAnalyticsInputBuilder(reader, analysis.AnalyticsInputOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return build
}

// F1-A01: production code reproduces the hashes, sizes and digests of the fixed vector.
func TestAnalyticsInputReproducesTheFixedVector(t *testing.T) {
	v, reader, command := load(t)
	var ledgerFile, manifestFile bytes.Buffer

	got, err := builder(t, reader)(context.Background(), command, &ledgerFile, &manifestFile)
	if err != nil {
		t.Fatal(err)
	}

	if got.AnalysisConfigHash != v.ConfigHash || got.AnalysisInputHash != v.InputHash {
		t.Fatalf("config %s input %s", got.AnalysisConfigHash, got.AnalysisInputHash)
	}
	for name, file := range map[string]struct {
		body     []byte
		artifact analyticsinput.Artifact
		size     int64
		sha256   string
	}{
		"ledger": {ledgerFile.Bytes(), got.LedgerRevisionContent,
			v.Identity.LedgerRevisionContent.ByteSize, v.Identity.LedgerRevisionContent.SHA256},
		"manifest": {manifestFile.Bytes(), got.ReconciliationManifest,
			v.Identity.ReconciliationManifest.ByteSize, v.Identity.ReconciliationManifest.SHA256},
	} {
		sum := sha256.Sum256(file.body)
		if int64(len(file.body)) != file.size || hex.EncodeToString(sum[:]) != file.sha256 ||
			file.artifact.ByteSize != file.size || file.artifact.SHA256 != file.sha256 {
			t.Errorf("%s: %d bytes %x, artifact %+v", name, len(file.body), sum, file.artifact)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

// A file that was not fully written must never be described by a result.
func TestAnalyticsInputIsNotReportedForAFailedWrite(t *testing.T) {
	_, reader, command := load(t)
	build := builder(t, reader)
	var ok bytes.Buffer

	for name, run := range map[string]func() (analyticsinput.Result, error){
		"ledger": func() (analyticsinput.Result, error) {
			return build(context.Background(), command, failingWriter{}, &ok)
		},
		"manifest": func() (analyticsinput.Result, error) {
			return build(context.Background(), command, &ok, shortWriter{})
		},
	} {
		if got, err := run(); !errors.Is(err, analyticsinput.ErrUnavailable) || got.AnalysisInputHash != "" {
			t.Errorf("%s: %v %+v", name, err, got)
		}
	}
}

func TestAnalyticsInputBuilderRefusesAnUnusableSetup(t *testing.T) {
	_, reader, _ := load(t)
	for name, size := range map[string]int{"negative": -1, "too large": analyticsrevision.MaxPageSize + 1} {
		if _, err := analysis.NewAnalyticsInputBuilder(reader, analysis.AnalyticsInputOptions{PageSize: size}); err == nil {
			t.Error(name)
		}
	}
	if _, err := analysis.NewAnalyticsInputBuilder(nil, analysis.AnalyticsInputOptions{}); err == nil {
		t.Error("no reader")
	}
}
