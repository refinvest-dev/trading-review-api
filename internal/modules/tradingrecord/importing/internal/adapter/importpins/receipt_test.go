package importpins_test

import (
	"errors"
	"testing"

	codec "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestDecodeNativeReceiptDoesNotRequireActualTermsOrCurrentProvider(t *testing.T) {
	b := nativeFixture(t)
	// There is deliberately no terms/current provider parameter on receipt reading.
	p, err := codec.DecodeNativeReceipt(b.policy, b.rawPin, b.origin, string(b.manifest), string(b.evidence))
	if err != nil || p.VersionsJSON() != b.rawPin || p.Policy() != b.policy {
		t.Fatalf("original native receipt depended on execution availability: %v", err)
	}
	b.origin.HashRule = "FUTURE_READER"
	if _, err := codec.DecodeNativeReceipt(b.policy, b.rawPin, b.origin, string(b.manifest), string(b.evidence)); !errors.Is(err, pins.ErrUnsupportedProfile) {
		t.Fatalf("unsupported stored profile was guessed/called corruption: %v", err)
	}
}

func TestDecodeNativeReceiptRequiresOriginalMetadataBytesAndPinBinding(t *testing.T) {
	b := nativeFixture(t)
	if value, err := codec.DecodeNativeReceipt(b.policy, b.rawPin+" ", b.origin, string(b.manifest), string(b.evidence)); !errors.Is(err, pins.ErrBinding) || value.VersionsJSON() != "" {
		t.Fatalf("re-serialized pin replaced original receipt: %v", err)
	}
	if value, err := codec.DecodeNativeReceipt(b.policy, b.rawPin, b.origin, "", string(b.evidence)); !errors.Is(err, pins.ErrBinding) || value.VersionsJSON() != "" {
		t.Fatalf("missing history metadata returned partial receipt: %v", err)
	}
}
