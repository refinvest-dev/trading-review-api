package pinidentity_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"unicode/utf8"

	identity "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins/pinidentity"
)

func FuzzVerify(f *testing.F) {
	fixture := readOracle(f)
	for _, test := range fixture.ValidCases {
		f.Add(string(test.InputVersionSet))
	}
	for _, test := range fixture.InvalidInputs {
		raw := test.RawJSON
		if test.UTF8Hex != "" {
			decoded, err := hex.DecodeString(test.UTF8Hex)
			if err != nil {
				f.Fatal(err)
			}
			raw = string(decoded)
		}
		f.Add(raw)
	}
	f.Add(`{"x":"\\ud800"}`)
	f.Add(`{"x":"\ud800"}`)

	f.Fuzz(func(t *testing.T, raw string) {
		result, err := identity.Verify(raw)
		if err != nil {
			if result != (identity.Verification{}) {
				t.Fatal("failed verification returned partial output")
			}
			return
		}

		for _, step := range []identity.Fingerprint{result.Normalizer, result.Reconstruction, result.Composite} {
			if len(step.CanonicalJSON) > identity.MaxInputBytes ||
				!utf8.ValidString(step.CanonicalJSON) || !json.Valid([]byte(step.CanonicalJSON)) {
				t.Fatal("successful verification returned invalid or unbounded canonical output")
			}
			hash := sha256.Sum256([]byte(step.CanonicalJSON))
			if hex.EncodeToString(hash[:]) != step.SHA256 {
				t.Fatal("canonical bytes and computed hash differ")
			}
		}
	})
}
