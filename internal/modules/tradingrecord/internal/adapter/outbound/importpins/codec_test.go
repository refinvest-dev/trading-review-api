package importpins

import (
	"errors"
	"strings"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

const validJSON = `{"normalizer":{"sourceDialectVersionsByArtifactRole":{"TRADE_HISTORY":"TRADE_V1","POSITION_HISTORY":"POSITION_V1"},"adapterVersion":"ADAPTER_V1","normalizerVersion":"NORMALIZER_V1","canonicalSchemaVersion":"CANONICAL_V1","implementationDigest":"digest-n","versionSetHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"reconstruction":{"instrumentTermsVersionByInstrument":{},"reconstructionPolicyVersion":"RECONSTRUCTION_V1","reconciliationVersion":"RECONCILIATION_V1","reviewUnitSchemaVersion":"REVIEW_V1","evidenceSchemaVersion":"EVIDENCE_V1","implementationDigest":"digest-r","versionSetHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},"versionSetHash":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}`

func policy() importing.Policy {
	return importing.Policy{
		DataPolicyVersion:     "TRADING_DATA_POLICY_V1",
		RetentionPolicy:       "TRADING_RETENTION_V1",
		MaskingPolicyVersion:  "SOURCE_EVIDENCE_MASK_V1",
		EvidenceRetention:     "BOOK_LIFECYCLE",
		DeletionPolicyVersion: "TRADING_DELETION_V1",
	}
}

func TestDecodeRetainsExactMetadataAndRejectsAmbiguity(t *testing.T) {
	raw := " \n" + validJSON + "\t"
	got, err := Decode(policy(), raw)
	if err != nil ||
		got.VersionsJSON != raw ||
		got.Versions.Analytics != nil ||
		got.Versions.Reconstruction.InstrumentTermsVersionByInstrument == nil {
		t.Fatal("pin text/shape changed", err)
	}

	for name, bad := range map[string]string{
		"empty":        "{}",
		"null":         "null",
		"array":        "[]",
		"trailing":     validJSON + "{}",
		"duplicate":    strings.Replace(validJSON, `"normalizer":`, `"normalizer":{},"normalizer":`, 1),
		"folded key":   strings.Replace(validJSON, `"normalizer":`, `"Normalizer":`, 1),
		"unknown":      strings.Replace(validJSON, `"adapterVersion":`, `"extra":null,"adapterVersion":`, 1),
		"unknown role": strings.Replace(validJSON, `"TRADE_HISTORY":`, `"OTHER":`, 1),
		"lone high":    strings.Replace(validJSON, `"digest-n"`, `"\ud800"`, 1),
		"lone low":     strings.Replace(validJSON, `"digest-n"`, `"\udc00"`, 1),
		"invalid raw":  strings.Replace(validJSON, "digest-n", string([]byte{0xff}), 1),
		"missing pin":  strings.Replace(validJSON, `"adapterVersion":"ADAPTER_V1",`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(policy(), bad); !errors.Is(err, command.ErrIntegrity) {
				t.Fatal("ambiguous/corrupt metadata accepted", err)
			}
		})
	}

	for _, digest := range []string{`\ud83d\ude00`, `�`, `literal\\uD800`} {
		if _, err := Decode(policy(), strings.Replace(validJSON, "digest-n", digest, 1)); err != nil {
			t.Fatal("valid scalar/escaped slash rejected", err)
		}
	}
}
