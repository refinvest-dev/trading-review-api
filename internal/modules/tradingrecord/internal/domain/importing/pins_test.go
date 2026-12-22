package importing

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

func TestNewSessionRejectsIncompleteOrMutablePins(t *testing.T) {
	cases := map[string]func(*NewParams){
		"data policy":       func(p *NewParams) { p.Policy.DataPolicyVersion = "" },
		"retention":         func(p *NewParams) { p.Policy.RetentionPolicy = "" },
		"masking":           func(p *NewParams) { p.Policy.MaskingPolicyVersion = "" },
		"evidence scope":    func(p *NewParams) { p.Policy.EvidenceRetention = "RAW_LIFECYCLE" },
		"deletion policy":   func(p *NewParams) { p.Policy.DeletionPolicyVersion = "" },
		"trade dialect":     func(p *NewParams) { p.Versions.Normalizer.TradeHistoryDialectVersion = "" },
		"position dialect":  func(p *NewParams) { p.Versions.Normalizer.PositionHistoryDialectVersion = "" },
		"adapter":           func(p *NewParams) { p.Versions.Normalizer.AdapterVersion = "" },
		"normalizer":        func(p *NewParams) { p.Versions.Normalizer.NormalizerVersion = "" },
		"canonical schema":  func(p *NewParams) { p.Versions.Normalizer.CanonicalSchemaVersion = "" },
		"normalizer digest": func(p *NewParams) { p.Versions.Normalizer.ImplementationDigest = "" },
		"normalizer hash":   func(p *NewParams) { p.Versions.Normalizer.VersionSetHash = "" },
		"terms absent": func(p *NewParams) {
			p.Versions.Reconstruction.InstrumentTermsVersionByInstrument = nil
		},
		"terms empty key": func(p *NewParams) {
			p.Versions.Reconstruction.InstrumentTermsVersionByInstrument[""] = "TERMS_V1"
		},
		"terms empty version": func(p *NewParams) {
			p.Versions.Reconstruction.InstrumentTermsVersionByInstrument["BTCUSDT"] = ""
		},
		"reconstruction": func(p *NewParams) { p.Versions.Reconstruction.ReconstructionPolicyVersion = "" },
		"reconciliation": func(p *NewParams) { p.Versions.Reconstruction.ReconciliationVersion = "" },
		"review schema":  func(p *NewParams) { p.Versions.Reconstruction.ReviewUnitSchemaVersion = "" },
		"evidence schema": func(p *NewParams) {
			p.Versions.Reconstruction.EvidenceSchemaVersion = ""
		},
		"reconstruction digest": func(p *NewParams) { p.Versions.Reconstruction.ImplementationDigest = "" },
		"reconstruction hash":   func(p *NewParams) { p.Versions.Reconstruction.VersionSetHash = "" },
		"zero analytics":        func(p *NewParams) { p.Versions.Analytics = &versionset.AnalyticsVersions{} },
		"metrics absent": func(p *NewParams) {
			p.Versions.Analytics.MetricDefinitionVersionsByMetricID = nil
		},
		"metric missing": func(p *NewParams) {
			delete(p.Versions.Analytics.MetricDefinitionVersionsByMetricID, "ENTRY_WITHIN_WINDOW_AFTER_LOSS")
		},
		"extra metric without version": func(p *NewParams) {
			p.Versions.Analytics.MetricDefinitionVersionsByMetricID["EXTRA_METRIC"] = ""
		},
		"finding rules":      func(p *NewParams) { p.Versions.Analytics.FindingRuleSetVersion = "" },
		"analysis config":    func(p *NewParams) { p.Versions.Analytics.AnalysisConfigVersion = "" },
		"analytics evidence": func(p *NewParams) { p.Versions.Analytics.EvidenceSchemaVersion = "" },
		"analytics digest":   func(p *NewParams) { p.Versions.Analytics.ImplementationDigest = "" },
		"analytics hash":     func(p *NewParams) { p.Versions.Analytics.VersionSetHash = "" },
		"composite hash":     func(p *NewParams) { p.Versions.VersionSetHash = "" },
		"uppercase hash":     func(p *NewParams) { p.Versions.VersionSetHash = strings.Repeat("A", 64) },
		"short hash":         func(p *NewParams) { p.Versions.VersionSetHash = strings.Repeat("a", 63) },
		"nonhex hash":        func(p *NewParams) { p.Versions.VersionSetHash = strings.Repeat("g", 64) },
	}

	for name, value := range map[string]string{
		"latest":       "latest",
		"current":      "CURRENT",
		"whitespace":   " POLICY_V1 ",
		"NUL":          "POLICY\x00V1",
		"invalid UTF8": string([]byte{0xff}),
		"long version": strings.Repeat("v", 201),
	} {
		cases[name] = func(p *NewParams) { p.Policy.DataPolicyVersion = value }
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			parent, params, now := fixture(t)
			change(&params)

			if got, err := New(parent, params, now); got != nil || !errors.Is(err, ErrInvalidInput) {
				t.Fatal("incomplete/mutable pin accepted")
			}
		})
	}
}

func TestSessionPinsAreDetachedAtInputAndEverySnapshot(t *testing.T) {
	parent, params, now := fixture(t)
	session, err := New(parent, params, now)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := session.Snapshot()

	params.Policy.DataPolicyVersion = "OTHER_POLICY"
	params.Versions.VersionSetHash = "changed"
	params.Versions.Reconstruction.InstrumentTermsVersionByInstrument["BTCUSDT"] = "OTHER_TERMS"
	params.Versions.Analytics.FindingRuleSetVersion = "OTHER_RULES"
	delete(params.Versions.Analytics.MetricDefinitionVersionsByMetricID, "ENTRY_WITHIN_WINDOW_AFTER_LOSS")

	afterInput, err := session.Snapshot()
	if err != nil || !reflect.DeepEqual(before, afterInput) {
		t.Fatal("caller input mutation reached Session")
	}

	afterInput.Versions.Normalizer.NormalizerVersion = "OTHER_NORMALIZER"
	afterInput.Versions.Reconstruction.InstrumentTermsVersionByInstrument["BTCUSDT"] = ""
	afterInput.Versions.Analytics.VersionSetHash = "changed"
	clear(afterInput.Versions.Analytics.MetricDefinitionVersionsByMetricID)

	afterSnapshot, err := session.Snapshot()
	if err != nil || !reflect.DeepEqual(before, afterSnapshot) {
		t.Fatal("returned snapshot mutation reached Session")
	}
}

func TestSessionAllowsExplicitEmptyTermsAndAbsentAnalyticsWithoutDefaults(t *testing.T) {
	parent, params, now := fixture(t)
	params.Versions.Analytics = nil
	params.Versions.Reconstruction.InstrumentTermsVersionByInstrument = map[string]string{}
	params.Policy.DataPolicyVersion = strings.Repeat("한", 200)

	session, err := New(parent, params, now)
	if err != nil {
		t.Fatal("complete structural pin required a current registry/default", err)
	}

	got, err := session.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got.Versions.Analytics != nil ||
		got.Versions.Reconstruction.InstrumentTermsVersionByInstrument == nil ||
		len(got.Versions.Reconstruction.InstrumentTermsVersionByInstrument) != 0 ||
		got.Policy.DataPolicyVersion != params.Policy.DataPolicyVersion {
		t.Fatal("absent/empty metadata was defaulted, repinned or normalized")
	}

	got.Versions.Reconstruction.InstrumentTermsVersionByInstrument["BTCUSDT"] = "TERMS_V1"
	unchanged, _ := session.Snapshot()
	if len(unchanged.Versions.Reconstruction.InstrumentTermsVersionByInstrument) != 0 {
		t.Fatal("empty map remained shared")
	}
}
