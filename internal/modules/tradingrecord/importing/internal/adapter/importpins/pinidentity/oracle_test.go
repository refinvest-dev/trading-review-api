package pinidentity_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	identity "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins/pinidentity"
)

type oracle struct {
	FixtureVersion       int    `json:"fixtureVersion"`
	SpecificationVersion string `json:"specificationVersion"`
	ValidCases           []struct {
		ID              string          `json:"id"`
		InputVersionSet json.RawMessage `json:"inputVersionSet"`
		Normalizer      expectedStep    `json:"normalizer"`
		Reconstruction  expectedStep    `json:"reconstruction"`
		Composite       expectedStep    `json:"composite"`
	} `json:"validCases"`
	EquivalentInputs []struct {
		ID         string `json:"id"`
		BaseCaseID string `json:"baseCaseID"`
		RawJSON    string `json:"rawJson"`
	} `json:"equivalentInputs"`
	Relationships []struct {
		Left                string `json:"left"`
		Right               string `json:"right"`
		NormalizerEqual     bool   `json:"normalizerEqual"`
		ReconstructionEqual bool   `json:"reconstructionEqual"`
		CompositeEqual      bool   `json:"compositeEqual"`
	} `json:"relationships"`
	InvalidInputs []struct {
		ID              string `json:"id"`
		RawJSON         string `json:"rawJson"`
		UTF8Hex         string `json:"utf8Hex"`
		ExpectedFailure string `json:"expectedFailure"`
	} `json:"invalidInputs"`
}

type expectedStep struct {
	Projection    json.RawMessage `json:"projection"`
	CanonicalJSON string          `json:"canonicalJson"`
	UTF8Hex       string          `json:"canonicalUtf8Hex"`
	SHA256        string          `json:"expectedSha256"`
}

func readOracle(t testing.TB) oracle {
	t.Helper()
	raw, err := os.ReadFile("../../../../../../../../experiments/importpinidentity/testdata/normalization-pin-hash-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	if hex.EncodeToString(hash[:]) != "26cc664a6aad8def936d45df4caae9dc0431bbd4bde582927b4e91fb59069fac" {
		t.Fatal("fixed Context oracle bytes differ; review the source revision, do not regenerate expected values")
	}

	var fixture oracle
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.FixtureVersion != 1 || fixture.SpecificationVersion != identity.Specification ||
		len(fixture.ValidCases) != 6 || len(fixture.EquivalentInputs) != 3 ||
		len(fixture.Relationships) != 3 || len(fixture.InvalidInputs) != 24 {
		t.Fatal("unexpected fixed oracle version or coverage")
	}
	return fixture
}

func assertStep(t *testing.T, actual identity.Fingerprint, expected expectedStep) {
	t.Helper()
	if actual.CanonicalJSON != expected.CanonicalJSON ||
		hex.EncodeToString([]byte(actual.CanonicalJSON)) != expected.UTF8Hex || actual.SHA256 != expected.SHA256 {
		t.Fatal("canonical JSON, UTF-8 bytes or SHA-256 differ from the fixed oracle")
	}

	var projection, decoded any
	if err := json.Unmarshal(expected.Projection, &projection); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(actual.CanonicalJSON), &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, projection) {
		t.Fatal("canonical output differs from the fixed projection")
	}
}

func TestVerify_ContextOracle_ExactProjectionBytesAndHashes(t *testing.T) {
	fixture := readOracle(t)
	for _, test := range fixture.ValidCases {
		t.Run(test.ID, func(t *testing.T) {
			result, err := identity.Verify(string(test.InputVersionSet))
			if err != nil {
				t.Fatal(err)
			}

			for _, step := range []struct {
				name     string
				actual   identity.Fingerprint
				expected expectedStep
			}{
				{"normalizer", result.Normalizer, test.Normalizer},
				{"reconstruction", result.Reconstruction, test.Reconstruction},
				{"composite", result.Composite, test.Composite},
			} {
				t.Run(step.name, func(t *testing.T) { assertStep(t, step.actual, step.expected) })
			}
		})
	}
}

func TestVerify_ContextOracle_EquivalentFormsAndIndependentComponents(t *testing.T) {
	fixture := readOracle(t)
	results := map[string]identity.Verification{}
	for _, test := range fixture.ValidCases {
		result, err := identity.Verify(string(test.InputVersionSet))
		if err != nil {
			t.Fatal(err)
		}
		results[test.ID] = result
	}

	for _, test := range fixture.EquivalentInputs {
		t.Run(test.ID, func(t *testing.T) {
			result, err := identity.Verify(test.RawJSON)
			if err != nil || result != results[test.BaseCaseID] {
				t.Fatalf("equivalent form differs: %v", err)
			}
		})
	}
	for _, test := range fixture.Relationships {
		t.Run(test.Left+"_to_"+test.Right, func(t *testing.T) {
			left, right := results[test.Left], results[test.Right]
			if (left.Normalizer == right.Normalizer) != test.NormalizerEqual ||
				(left.Reconstruction == right.Reconstruction) != test.ReconstructionEqual ||
				(left.Composite == right.Composite) != test.CompositeEqual {
				t.Fatal("component independence or composite propagation differs")
			}
		})
	}
}

func TestVerify_ContextOracle_RejectedInputsReturnNoPartialResult(t *testing.T) {
	for _, test := range readOracle(t).InvalidInputs {
		t.Run(test.ID, func(t *testing.T) {
			raw := test.RawJSON
			if test.UTF8Hex != "" {
				bytes, err := hex.DecodeString(test.UTF8Hex)
				if err != nil {
					t.Fatal(err)
				}
				raw = string(bytes)
			}

			result, err := identity.Verify(raw)
			if !errors.Is(err, identity.Failure(test.ExpectedFailure)) || result != (identity.Verification{}) {
				t.Fatalf("want zero result and %s, got %v", test.ExpectedFailure, err)
			}
		})
	}
}
