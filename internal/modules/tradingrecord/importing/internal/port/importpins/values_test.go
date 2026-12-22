package importpins_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

// Deliberately structural, not an approved Native pin. Common copying must not
// claim to validate raw/typed agreement, the hash rule or legacy read support.
func structuralSelection() pins.Selection {
	hash := strings.Repeat("a", 64)
	return pins.Selection{
		Policy: importing.Policy{
			DataPolicyVersion: "POLICY", RetentionPolicy: "RETENTION", MaskingPolicyVersion: "MASK",
			EvidenceRetention: "BOOK_LIFECYCLE", DeletionPolicyVersion: "DELETE",
		},
		Versions: versionset.Versions{
			Normalizer: versionset.NormalizerVersions{
				TradeHistoryDialectVersion: "TRADE", PositionHistoryDialectVersion: "POSITION", AdapterVersion: "ADAPTER",
				NormalizerVersion: "NORMALIZER", CanonicalSchemaVersion: "CANONICAL", ImplementationDigest: "digest", VersionSetHash: hash,
			},
			Reconstruction: versionset.ReconstructionVersions{
				InstrumentTermsVersionByInstrument: map[string]string{"instrument": "TERMS"},
				ReconstructionPolicyVersion:        "RECONSTRUCTION", ReconciliationVersion: "RECONCILIATION",
				ReviewUnitSchemaVersion: "REVIEW", EvidenceSchemaVersion: "EVIDENCE",
				ImplementationDigest: "digest", VersionSetHash: hash,
			},
			Analytics: &versionset.AnalyticsVersions{
				MetricDefinitionVersionsByMetricID: map[string]string{
					"ENTRY_WITHIN_WINDOW_AFTER_LOSS": "1", "INITIAL_EXPOSURE_CHANGE_AFTER_LOSS": "1",
					"WIN_LOSS_HOLDING_DURATION_DIFFERENCE": "1",
				},
				FindingRuleSetVersion: "RULES", AnalysisConfigVersion: "CONFIG", EvidenceSchemaVersion: "EVIDENCE",
				ImplementationDigest: "digest", VersionSetHash: hash,
			},
			VersionSetHash: hash,
		},
		VersionsJSON: "{\r\n  \"structural\":true\r\n}\r\n",
	}
}

func TestPinnedValues_OwnInputAndReturnedMapsAndAnalytics(t *testing.T) {
	source := structuralSelection()
	p, err := pins.NewPinnedValues(source)
	if err != nil {
		t.Fatal(err)
	}
	raw := source.VersionsJSON
	source.Versions.Reconstruction.InstrumentTermsVersionByInstrument["instrument"] = "changed"
	source.Versions.Analytics.FindingRuleSetVersion = "changed"
	source.Versions.Analytics.MetricDefinitionVersionsByMetricID["ENTRY_WITHIN_WINDOW_AFTER_LOSS"] = "changed"
	source.Policy.DataPolicyVersion = "changed"
	source.VersionsJSON = "changed"

	returned := p.Versions()
	if returned.Reconstruction.InstrumentTermsVersionByInstrument["instrument"] != "TERMS" ||
		returned.Analytics.FindingRuleSetVersion != "RULES" ||
		returned.Analytics.MetricDefinitionVersionsByMetricID["ENTRY_WITHIN_WINDOW_AFTER_LOSS"] != "1" ||
		p.Policy().DataPolicyVersion != "POLICY" || p.VersionsJSON() != raw {
		t.Fatal("input aliases changed owned pin metadata")
	}
	returned.Reconstruction.InstrumentTermsVersionByInstrument["instrument"] = "caller"
	returned.Analytics.MetricDefinitionVersionsByMetricID["ENTRY_WITHIN_WINDOW_AFTER_LOSS"] = "caller"
	returned.Analytics.FindingRuleSetVersion = "caller"
	if again := p.Versions(); again.Reconstruction.InstrumentTermsVersionByInstrument["instrument"] != "TERMS" ||
		again.Analytics.FindingRuleSetVersion != "RULES" ||
		again.Analytics.MetricDefinitionVersionsByMetricID["ENTRY_WITHIN_WINDOW_AFTER_LOSS"] != "1" {
		t.Fatal("getter exposed owned mutable data")
	}
}

func TestPinnedValues_StructuralBoundaryAndNilAnalytics(t *testing.T) {
	s := structuralSelection()
	s.Versions.Analytics = nil
	p, err := pins.NewPinnedValues(s)
	if err != nil || p.Versions().Analytics != nil {
		t.Fatalf("nil Analytics changed: %v", err)
	}
	for _, raw := range []string{"", string([]byte{0xff}), strings.Repeat("x", pins.MaxPinBytes+1)} {
		s.VersionsJSON = raw
		if value, err := pins.NewPinnedValues(s); err == nil || value.VersionsJSON() != "" {
			t.Fatal("invalid/budget input produced partial values")
		}
	}
}

func TestArchiveInputs_OwnBytesAndExactBoundaries(t *testing.T) {
	manifest := []byte("{\r\n}\r\n")
	a, err := pins.NewArchiveInputs(manifest, []byte("e"), []byte("t"))
	if err != nil {
		t.Fatal(err)
	}
	manifest[0] = '!'
	if a.Manifest.Raw() != "{\r\n}\r\n" || a.Manifest.Size() != 6 {
		t.Fatal("raw artifact bytes were normalized or aliased")
	}
	hash := sha256.Sum256([]byte(a.Manifest.Raw()))
	if a.Manifest.SHA256() != hex.EncodeToString(hash[:]) {
		t.Fatal("artifact digest differs from its owned bytes")
	}
	for _, test := range []struct {
		name  string
		role  int
		limit int
	}{
		{"manifest", 0, pins.MaxManifestBytes},
		{"evidence", 1, pins.MaxEvidenceBytes},
		{"terms", 2, pins.MaxTermsBytes},
	} {
		t.Run(test.name, func(t *testing.T) {
			inputs := [][]byte{[]byte("m"), []byte("e"), []byte("t")}
			inputs[test.role] = bytes.Repeat([]byte("x"), test.limit)
			if _, err := pins.NewArchiveInputs(inputs[0], inputs[1], inputs[2]); err != nil {
				t.Fatal(err)
			}
			inputs[test.role] = append(inputs[test.role], 'x')
			if _, err := pins.NewArchiveInputs(inputs[0], inputs[1], inputs[2]); !errors.Is(err, pins.ErrBudget) {
				t.Fatalf("role overflow escaped: %v", err)
			}
			inputs[test.role] = nil
			if _, err := pins.NewArchiveInputs(inputs[0], inputs[1], inputs[2]); !errors.Is(err, pins.ErrInvalidValues) {
				t.Fatalf("empty role escaped: %v", err)
			}
		})
	}
}

func TestNativeOrigin_ExactRuleIDsAndDigests(t *testing.T) {
	valid := pins.NativeOrigin{
		HashRule: pins.NativeHashRule, ManifestSHA256: strings.Repeat("a", 64),
		ProfileID: "profile-1", EvidenceSHA256: strings.Repeat("b", 64),
		TermsID: "terms-1", TermsSHA256: strings.Repeat("c", 64),
	}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*pins.NativeOrigin)
		want   error
	}{
		{"zero-rule", func(o *pins.NativeOrigin) { o.HashRule = "" }, pins.ErrInvalidValues},
		{"unknown-rule", func(o *pins.NativeOrigin) { o.HashRule = "FUTURE" }, pins.ErrUnsupportedProfile},
		{"uppercase-sha", func(o *pins.NativeOrigin) { o.ManifestSHA256 = strings.Repeat("A", 64) }, pins.ErrInvalidValues},
		{"non-ascii-id", func(o *pins.NativeOrigin) { o.ProfileID = "프로필" }, pins.ErrInvalidValues},
		{"leading-symbol", func(o *pins.NativeOrigin) { o.TermsID = "-terms" }, pins.ErrInvalidValues},
		{"long-id", func(o *pins.NativeOrigin) { o.TermsID = strings.Repeat("x", 101) }, pins.ErrInvalidValues},
	} {
		t.Run(test.name, func(t *testing.T) {
			o := valid
			test.mutate(&o)
			if err := o.Validate(); !errors.Is(err, test.want) {
				t.Fatalf("wrong rule/id/digest classification: %v", err)
			}
		})
	}
}

func TestPreparedSelection_ZeroDigestLinksAndValueCopies(t *testing.T) {
	s := structuralSelection()
	s.Versions.Analytics = nil
	p, err := pins.NewPinnedValues(s)
	if err != nil {
		t.Fatal(err)
	}
	a, err := pins.NewArchiveInputs([]byte("m"), []byte("e"), []byte("t"))
	if err != nil {
		t.Fatal(err)
	}
	o := pins.NativeOrigin{HashRule: pins.NativeHashRule, ProfileID: "p", TermsID: "t",
		ManifestSHA256: a.Manifest.SHA256(), EvidenceSHA256: a.Evidence.SHA256(), TermsSHA256: a.Terms.SHA256()}
	prepared, err := pins.NewPreparedSelection(p, o, a)
	if err != nil {
		t.Fatal(err)
	}
	o.ProfileID = "caller"
	a.Manifest = a.Terms
	returned := prepared.Archives()
	returned.Evidence = returned.Terms
	if prepared.Origin().ProfileID != "p" || prepared.Archives().Manifest.Raw() != "m" || prepared.Archives().Evidence.Raw() != "e" {
		t.Fatal("input/returned value mutation changed owned preparation")
	}
	if _, err := pins.NewPreparedSelection(p, prepared.Origin(), a); !errors.Is(err, pins.ErrBinding) {
		t.Fatalf("wrong artifact reference escaped: %v", err)
	}
	if _, err := pins.NewPreparedSelection(pins.PinnedValues{}, prepared.Origin(), prepared.Archives()); !errors.Is(err, pins.ErrInvalidValues) {
		t.Fatalf("zero pin escaped: %v", err)
	}
	if _, err := pins.NewPreparedSelection(p, prepared.Origin(), pins.ArchiveInputs{}); !errors.Is(err, pins.ErrInvalidValues) {
		t.Fatalf("zero archive escaped: %v", err)
	}
	for _, mode := range []string{"analytics", "empty-terms"} {
		t.Run(mode, func(t *testing.T) {
			s := structuralSelection()
			if mode == "empty-terms" {
				s.Versions.Analytics = nil
				s.Versions.Reconstruction.InstrumentTermsVersionByInstrument = map[string]string{}
			}
			unsupported, err := pins.NewPinnedValues(s)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pins.NewPreparedSelection(unsupported, prepared.Origin(), prepared.Archives()); !errors.Is(err, pins.ErrUnsupportedProfile) {
				t.Fatalf("non-Native profile escaped the preparation boundary: %v", err)
			}
		})
	}
}
