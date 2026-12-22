package importpins

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestSupplyInstrumentCountBoundary(t *testing.T) {
	schemas, err := compileSupplySchemas()
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{128, 129} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			f := newSupplyFixture(t)
			descriptor := f.terms["instruments"].([]any)[0].(map[string]any)
			var instruments []any
			for i := 0; i < count; i++ {
				value := supplyCopy(t, descriptor)
				value["instrumentId"] = fmt.Sprintf("instrument-%d", i)
				instruments = append(instruments, value)
			}
			f.terms["instruments"] = instruments
			var target bindingTerms
			err := schemas.decode(context.Background(), "terms", string(supplyEncode(f.terms)), &target)
			if count == 128 && err != nil {
				t.Fatal(err)
			}
			if count == 129 && !errors.Is(err, pinport.ErrBudget) {
				t.Fatal("instrument budget category", err)
			}
		})
	}
}

func TestSupplySchemaStrictRawAndLiteralNumbers(t *testing.T) {
	schemas, err := compileSupplySchemas()
	if err != nil {
		t.Fatal(err)
	}
	f := newSupplyFixture(t)
	original := string(supplyEncode(f.release))
	for _, test := range []struct{ name, raw string }{
		{"BOM", "\ufeff" + original},
		{"duplicate", strings.Replace(original, `"schemaVersion":1`, `"schemaVersion":1,"schemaVersion":1`, 1)},
		{"escaped-duplicate", strings.Replace(original, `"schemaVersion":1`, `"schemaVersion":1,"schema\u0056ersion":1`, 1)},
		{"case-alias", strings.Replace(original, `"schemaVersion":1`, `"SchemaVersion":1`, 1)},
		{"surrogate", strings.Replace(original, "synthetic-release-v1", `\ud800`, 1)},
		{"invalid-utf8", original[:len(original)-1] + string([]byte{0xff}) + "}"},
		{"float-version", strings.Replace(original, `"schemaVersion":1`, `"schemaVersion":1.0`, 1)},
		{"exponent-version", strings.Replace(original, `"schemaVersion":1`, `"schemaVersion":1e0`, 1)},
		{"bool-version", strings.Replace(original, `"schemaVersion":1`, `"schemaVersion":true`, 1)},
		{"trailing", original + " {}"},
		{"missing", `{"schemaVersion":1}`},
		{"null", `null`},
		{"huge-number", strings.Replace(original, `"schemaVersion":1`, `"schemaVersion":1e999999999`, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			var target supplyRelease
			if err := schemas.decode(context.Background(), "release", test.raw, &target); err == nil {
				t.Fatal("invalid raw accepted")
			}
		})
	}
	terms := string(supplyEncode(f.terms))
	for _, literal := range []string{"8.0", "8e0", "true", "101", "-1", "null"} {
		t.Run("precision-"+literal, func(t *testing.T) {
			raw := strings.Replace(terms, `"settlementPrecision":8`, `"settlementPrecision":`+literal, 1)
			var target bindingTerms
			if err := schemas.decode(context.Background(), "terms", raw, &target); err == nil {
				t.Fatal("nonliteral/out-of-range precision")
			}
		})
	}
}

func TestSupplyByteAndDepthBoundaries(t *testing.T) {
	schemas, err := compileSupplySchemas()
	if err != nil {
		t.Fatal(err)
	}
	f := newSupplyFixture(t)
	for _, test := range []struct {
		kind         string
		value        any
		limit, depth int
	}{
		{"release", f.release, maxReleaseBytes, 4}, {"manifest", f.manifest, pinport.MaxManifestBytes, 4},
		{"evidence", f.evidence, pinport.MaxEvidenceBytes, 2}, {"terms", f.terms, pinport.MaxTermsBytes, 3},
	} {
		t.Run(test.kind, func(t *testing.T) {
			raw := string(supplyEncode(test.value))
			padded := raw + strings.Repeat(" ", test.limit-len(raw))
			var target map[string]any
			if err := schemas.decode(context.Background(), test.kind, padded, &target); err != nil {
				t.Fatal("exact byte limit", err)
			}
			if err := schemas.decode(context.Background(), test.kind, padded+" ", &target); !errors.Is(err, pinport.ErrBudget) {
				t.Fatal("byte budget", err)
			}
			deep := strings.Repeat(`{"x":`, test.depth+1) + `"value"` + strings.Repeat("}", test.depth+1)
			if err := schemas.decode(context.Background(), test.kind, deep, &target); !errors.Is(err, pinport.ErrBudget) {
				t.Fatal("depth budget", err)
			}
		})
	}
}

func FuzzSupplyReleaseRejectsWithoutPanic(f *testing.F) {
	f.Add(`{"schemaVersion":1}`)
	f.Add(`{"schemaVersion":1.0}`)
	f.Add(`{"schemaVersion":1,"schemaVersion":1}`)
	schemas, err := compileSupplySchemas()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > maxReleaseBytes+1 {
			return
		}
		var target supplyRelease
		_ = schemas.decode(context.Background(), "release", raw, &target)
	})
}
