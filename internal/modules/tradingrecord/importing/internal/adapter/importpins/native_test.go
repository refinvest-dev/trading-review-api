package importpins_test

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"

	codec "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestBindNative_PreservesExactInputsAndSelection(t *testing.T) {
	b := nativeFixture(t)
	p, err := codec.BindNative(b.values(t), b.origin, b.archives(t))
	if err != nil {
		t.Fatal(err)
	}
	if p.Pins().VersionsJSON() != b.rawPin || p.Pins().Policy() != b.policy || p.Origin() != b.origin ||
		p.Archives().Manifest.Raw() != string(b.manifest) || p.Archives().Evidence.Raw() != string(b.evidence) ||
		p.Archives().Terms.Raw() != string(b.terms) {
		t.Fatal("binding normalized or replaced original values")
	}
}

func TestBindNative_MismatchedMetadataAndSyntax_ReturnNoPreparedValue(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*testing.T, *nativeBundle)
	}{
		{"profile", func(_ *testing.T, b *nativeBundle) { b.origin.ProfileID = "wrong-profile" }},
		{"terms-id", func(_ *testing.T, b *nativeBundle) { b.origin.TermsID = "wrong-terms" }},
		{"digest-link", func(_ *testing.T, b *nativeBundle) { b.origin.ManifestSHA256 = strings.Repeat("a", 64) }},
		{"raw-pin-format", func(_ *testing.T, b *nativeBundle) { b.rawPin += " " }},
		{"evidence-profile", func(t *testing.T, b *nativeBundle) {
			e := document(t, b.evidence)
			e["profileID"] = "wrong-profile"
			b.evidence = encodeDocument(t, e)
			b.rebindReferences(t)
		}},
		{"policy", func(t *testing.T, b *nativeBundle) {
			m := document(t, b.manifest)
			m["profiles"].([]any)[0].(map[string]any)["policy"].(map[string]any)["retentionPolicy"] = "OTHER"
			b.manifest = encodeDocument(t, m)
			b.refreshDigests(t)
		}},
		{"duplicate-profile", func(t *testing.T, b *nativeBundle) {
			m := document(t, b.manifest)
			profiles := m["profiles"].([]any)
			m["profiles"] = append(profiles, profiles[0])
			b.manifest = encodeDocument(t, m)
			b.refreshDigests(t)
		}},
		{"dangling-policy-binding", func(t *testing.T, b *nativeBundle) {
			m := document(t, b.manifest)
			m["policyBindings"].(map[string]any)["OTHER"] = "missing-profile"
			b.manifest = encodeDocument(t, m)
			b.refreshDigests(t)
		}},
		{"duplicate-instrument", func(t *testing.T, b *nativeBundle) {
			terms := document(t, b.terms)
			instruments := terms["instruments"].([]any)
			terms["instruments"] = append(instruments, instruments[0])
			b.terms = encodeDocument(t, terms)
			b.rebindReferences(t)
		}},
		{"terms-version", func(t *testing.T, b *nativeBundle) {
			terms := document(t, b.terms)
			terms["instruments"].([]any)[0].(map[string]any)["instrumentTermsVersion"] = "OTHER"
			b.terms = encodeDocument(t, terms)
			b.rebindReferences(t)
		}},
		{"scope", func(t *testing.T, b *nativeBundle) {
			terms := document(t, b.terms)
			terms["scope"].(map[string]any)["positionMode"] = "HEDGE"
			b.terms = encodeDocument(t, terms)
			b.rebindReferences(t)
		}},
		{"wrong-role", func(t *testing.T, b *nativeBundle) {
			b.manifest, b.terms = b.terms, b.manifest
			b.refreshDigests(t)
		}},
		{"case-alias", func(t *testing.T, b *nativeBundle) {
			b.evidence = bytes.Replace(b.evidence, []byte(`"schemaVersion"`), []byte(`"SchemaVersion"`), 1)
			b.rebindReferences(t)
		}},
		{"duplicate-key", func(t *testing.T, b *nativeBundle) {
			b.manifest = append([]byte(`{"schemaVersion":1,`), b.manifest[1:]...)
			b.refreshDigests(t)
		}},
		{"bom", func(t *testing.T, b *nativeBundle) {
			b.manifest = append([]byte{0xef, 0xbb, 0xbf}, b.manifest...)
			b.refreshDigests(t)
		}},
		{"utf8", func(t *testing.T, b *nativeBundle) {
			b.manifest = append(b.manifest, 0xff)
			b.refreshDigests(t)
		}},
		{"surrogate", func(t *testing.T, b *nativeBundle) {
			b.manifest = bytes.Replace(b.manifest, []byte(`"synthetic-manifest-v1"`), []byte(`"\ud800"`), 1)
			b.refreshDigests(t)
		}},
		{"trailing-json", func(t *testing.T, b *nativeBundle) {
			b.manifest = append(b.manifest, []byte(` {}`)...)
			b.refreshDigests(t)
		}},
		{"schema-number-exponent", func(t *testing.T, b *nativeBundle) {
			b.manifest = bytes.Replace(b.manifest, []byte(`"schemaVersion": 1`), []byte(`"schemaVersion": 1e0`), 1)
			b.refreshDigests(t)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := nativeFixture(t)
			test.mutate(t, &b)
			p, err := codec.BindNative(b.values(t), b.origin, b.archives(t))
			if err == nil || p.Pins().VersionsJSON() != "" || p.Origin().HashRule != "" {
				t.Fatal("bad metadata produced partial prepared values")
			}
		})
	}
}

func TestBindNative_TypedRawMismatchAndIdentityAndUnsupportedRule(t *testing.T) {
	b := nativeFixture(t)
	selection, err := codec.Decode(b.policy, b.rawPin)
	if err != nil {
		t.Fatal(err)
	}
	selection.Versions.Normalizer.AdapterVersion = "OTHER"
	p, err := pins.NewPinnedValues(selection)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.BindNative(p, b.origin, b.archives(t)); !errors.Is(err, pins.ErrBinding) {
		t.Fatalf("typed/raw mismatch escaped: %v", err)
	}

	root := document(t, []byte(b.rawPin))
	root["versionSetHash"] = strings.Repeat("a", 64)
	b.rawPin = string(encodeDocument(t, root))
	if _, err := codec.BindNative(b.values(t), b.origin, b.archives(t)); !errors.Is(err, pins.ErrIdentity) {
		t.Fatalf("unchecked composite identity: %v", err)
	}
	b = nativeFixture(t)
	b.origin.HashRule = "FUTURE_RULE"
	if _, err := codec.BindNative(b.values(t), b.origin, b.archives(t)); !errors.Is(err, pins.ErrUnsupportedProfile) {
		t.Fatalf("unknown rule guessed a decoder: %v", err)
	}
}

func TestBindNative_EvidenceBudgetBoundaryRetainsExactWhitespace(t *testing.T) {
	b := nativeFixture(t)
	b.evidence = append(b.evidence, bytes.Repeat([]byte(" "), pins.MaxEvidenceBytes-len(b.evidence))...)
	b.refreshDigests(t)
	m := document(t, b.manifest)
	m["profiles"].([]any)[0].(map[string]any)["approvalEvidenceSha256"] = b.origin.EvidenceSHA256
	b.manifest = encodeDocument(t, m)
	b.refreshDigests(t)
	p, err := codec.BindNative(b.values(t), b.origin, b.archives(t))
	if err != nil || p.Archives().Evidence.Raw() != string(b.evidence) {
		t.Fatalf("exact boundary changed bytes: %v", err)
	}
}

func TestBindNative_ContainerAndTermsCountLimitsRemainBudgetErrors(t *testing.T) {
	t.Run("native-terms-map", func(t *testing.T) {
		b := nativeFixture(t)
		root := document(t, []byte(b.rawPin))
		terms := map[string]any{}
		for i := range 129 {
			terms["instrument-"+strconv.Itoa(i)] = "TERMS_V1"
		}
		root["reconstruction"].(map[string]any)["instrumentTermsVersionByInstrument"] = terms
		b.rawPin = string(encodeDocument(t, root))
		if _, err := codec.BindNative(b.values(t), b.origin, b.archives(t)); !errors.Is(err, pins.ErrBudget) {
			t.Fatalf("pin count limit lost its resource classification: %v", err)
		}
	})
	t.Run("envelope-depth", func(t *testing.T) {
		b := nativeFixture(t)
		e := document(t, b.evidence)
		e["termsSnapshot"].(map[string]any)["snapshotID"] = map[string]any{"nested": "value"}
		b.evidence = encodeDocument(t, e)
		b.rebindReferences(t)
		if _, err := codec.BindNative(b.values(t), b.origin, b.archives(t)); !errors.Is(err, pins.ErrBudget) {
			t.Fatalf("envelope depth limit lost its resource classification: %v", err)
		}
	})
}

func TestBindNative_CoherentDescriptorChangeIsNotReleaseApproval(t *testing.T) {
	b := nativeFixture(t)
	terms := document(t, b.terms)
	terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = "0.200"
	b.terms = encodeDocument(t, terms)
	b.rebindReferences(t)
	if _, err := codec.BindNative(b.values(t), b.origin, b.archives(t)); err != nil {
		t.Fatal("binding-only negative control unexpectedly performs external support approval")
	}
	// Actual release/evidence/descriptor support must reject unauthorized changes
	// before a trusted provider uses this bound value for admission.
}

func TestBindNative_SharedSnapshotReadersCannotMutateOwnedValues(t *testing.T) {
	b := nativeFixture(t)
	p, err := codec.BindNative(b.values(t), b.origin, b.archives(t))
	if err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			for range 20 {
				v := p.Pins().Versions()
				v.Reconstruction.InstrumentTermsVersionByInstrument["instrument-example"] = "caller"
				o := p.Origin()
				o.ProfileID = "caller"
				a := p.Archives()
				a.Manifest = a.Terms
			}
		})
	}
	readers.Wait()
	if p.Origin() != b.origin || p.Pins().Versions().Reconstruction.InstrumentTermsVersionByInstrument["instrument-example"] != "TERMS_V1" ||
		p.Archives().Manifest.Raw() != string(b.manifest) {
		t.Fatal("concurrent reader mutated shared preparation")
	}
}
