package importpins_test

import (
	"errors"
	"strings"
	"testing"

	codec "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestDecodeStoredTermsReturnsCanonicalInstrumentsFromStoredBytes(t *testing.T) {
	b := nativeFixture(t)
	instruments, err := codec.DecodeStoredTerms(b.values(t), b.origin, string(b.terms))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(instruments, "[") || !strings.HasSuffix(instruments, "]") || strings.ContainsAny(instruments, " \n") {
		t.Fatalf("instruments must be a compact canonical array: %q", instruments)
	}
}

func TestDecodeStoredTermsRejectsBytesThatDoNotMatchTheOrigin(t *testing.T) {
	b := nativeFixture(t)
	values := b.values(t)

	for name, raw := range map[string]string{
		"empty":     "",
		"appended":  string(b.terms) + " ",
		"corrupted": strings.Replace(string(b.terms), "instruments", "instrumentz", 1),
		"oversized": strings.Repeat("x", pins.MaxTermsBytes+1),
	} {
		if _, err := codec.DecodeStoredTerms(values, b.origin, raw); err == nil {
			t.Errorf("%s terms were accepted", name)
		}
	}

	other := b.origin
	other.TermsSHA256 = strings.Repeat("0", 64)
	if _, err := codec.DecodeStoredTerms(values, other, string(b.terms)); !errors.Is(err, pins.ErrBinding) {
		t.Fatalf("a digest that is not the stored bytes: %v", err)
	}

	unsupported := b.origin
	unsupported.HashRule = "FUTURE_READER"
	if _, err := codec.DecodeStoredTerms(values, unsupported, string(b.terms)); err == nil {
		t.Fatal("an unsupported stored rule was decoded")
	}
}
