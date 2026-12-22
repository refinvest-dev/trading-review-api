package importpins_test

import (
	"encoding/json"
	"os"
	"testing"

	codec "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type nativeBundle struct {
	policy                    importing.Policy
	rawPin                    string
	origin                    pins.NativeOrigin
	manifest, evidence, terms []byte
}

func nativeFixture(t testing.TB) nativeBundle {
	t.Helper()
	read := func(name string) []byte {
		raw, err := os.ReadFile("../../../../../../../scripts/testdata/import-pin-supply/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	b := nativeBundle{manifest: read("manifest"), evidence: read("evidence"), terms: read("terms")}
	m := document(t, b.manifest)
	profile := m["profiles"].([]any)[0].(map[string]any)
	policy := profile["policy"].(map[string]any)
	b.policy = importing.Policy{
		DataPolicyVersion: policy["dataPolicyVersion"].(string), RetentionPolicy: policy["retentionPolicy"].(string),
		MaskingPolicyVersion: policy["maskingPolicyVersion"].(string), EvidenceRetention: policy["evidenceRetention"].(string),
		DeletionPolicyVersion: policy["deletionPolicyVersion"].(string),
	}
	b.rawPin = profile["versionSetJSON"].(string)
	b.origin = pins.NativeOrigin{HashRule: pins.NativeHashRule, ProfileID: profile["profileID"].(string),
		TermsID: document(t, b.terms)["snapshotID"].(string)}
	b.refreshDigests(t)
	return b
}

func document(t testing.TB, raw []byte) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func encodeDocument(t testing.TB, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (b nativeBundle) archives(t testing.TB) pins.ArchiveInputs {
	t.Helper()
	a, err := pins.NewArchiveInputs(b.manifest, b.evidence, b.terms)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (b *nativeBundle) refreshDigests(t testing.TB) {
	t.Helper()
	a := b.archives(t)
	b.origin.ManifestSHA256, b.origin.EvidenceSHA256, b.origin.TermsSHA256 = a.Manifest.SHA256(), a.Evidence.SHA256(), a.Terms.SHA256()
}

// These checksums are for deliberate synthetic metadata mutations, never oracle
// pin hashes or approved release data. Update only byte references, preserving pin.
func (b *nativeBundle) rebindReferences(t testing.TB) {
	t.Helper()
	b.refreshDigests(t)
	evidence := document(t, b.evidence)
	evidence["termsSnapshot"].(map[string]any)["sha256"] = b.origin.TermsSHA256
	b.evidence = encodeDocument(t, evidence)
	b.refreshDigests(t)
	manifest := document(t, b.manifest)
	manifest["profiles"].([]any)[0].(map[string]any)["approvalEvidenceSha256"] = b.origin.EvidenceSHA256
	b.manifest = encodeDocument(t, manifest)
	b.refreshDigests(t)
}

func (b nativeBundle) values(t testing.TB) pins.PinnedValues {
	t.Helper()
	selection, err := codec.Decode(b.policy, b.rawPin)
	if err != nil {
		t.Fatal(err)
	}
	p, err := pins.NewPinnedValues(selection)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
