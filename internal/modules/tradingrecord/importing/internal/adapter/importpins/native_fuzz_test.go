package importpins_test

import (
	"testing"

	codec "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func FuzzBindNative(f *testing.F) {
	seed := nativeFixture(f)
	values := seed.values(f)
	for i, raw := range [][]byte{seed.manifest, seed.evidence, seed.terms} {
		f.Add(raw, uint8(i))
		f.Add([]byte(`{"schemaVersion":1,"schemaVersion":1}`), uint8(i))
	}
	f.Add([]byte{0xff}, uint8(0))
	f.Fuzz(func(t *testing.T, raw []byte, role uint8) {
		b := seed
		switch role % 3 {
		case 0:
			b.manifest = raw
		case 1:
			b.evidence = raw
		case 2:
			b.terms = raw
		}
		a, err := pins.NewArchiveInputs(b.manifest, b.evidence, b.terms)
		if err != nil {
			return // The byte boundary is checked before any decode/hash binding.
		}
		o := b.origin
		o.ManifestSHA256, o.EvidenceSHA256, o.TermsSHA256 = a.Manifest.SHA256(), a.Evidence.SHA256(), a.Terms.SHA256()
		prepared, err := codec.BindNative(values, o, a)
		if err != nil {
			if prepared.Pins().VersionsJSON() != "" || prepared.Origin().HashRule != "" {
				t.Fatal("rejection exposed partially prepared values")
			}
			return
		}
		if prepared.Pins().VersionsJSON() != seed.rawPin || prepared.Origin() != o ||
			prepared.Archives().Manifest.Raw() != string(b.manifest) ||
			prepared.Archives().Evidence.Raw() != string(b.evidence) ||
			prepared.Archives().Terms.Raw() != string(b.terms) {
			t.Fatal("successful binding normalized or replaced input bytes")
		}
	})
}
