package importcreate_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
)

func TestVerifiedProviderFeedsActualCreateAndOriginalReceipt(t *testing.T) {
	h := setup(t)
	raw := map[string][]byte{}
	for _, kind := range []string{"release", "manifest", "evidence", "terms"} {
		value, err := os.ReadFile("../../../../../../scripts/testdata/import-pin-supply/" + kind + ".json")
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(value)
		raw[hex.EncodeToString(digest[:])] = value
	}
	expectedRaw, err := os.ReadFile("../../../../../../scripts/testdata/import-pin-supply/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected struct {
		Release string `json:"releaseSha256"`
		Builds  struct {
			Producer string `json:"producerArtifactSha256"`
			Reader   string `json:"readerArtifactSha256"`
			Compute  string `json:"computeArtifactSha256"`
		} `json:"actualBuilds"`
		Reports []string `json:"verifiedSupportReports"`
	}
	if err := json.Unmarshal(expectedRaw, &expected); err != nil {
		t.Fatal(err)
	}
	var inventory []string
	for key := range raw {
		inventory = append(inventory, key)
	}
	reads, verified := 0, 0
	prepare, cancel := context.WithCancel(h.ctx)
	resolver, err := tradingrecord.NewImportPinResolver(prepare, tradingrecord.ImportPinSupplyOptions{
		ReleaseSHA256: expected.Release, Inventory: inventory,
		ActualBuilds: tradingrecord.ImportPinBuildBindings{ProducerSHA256: expected.Builds.Producer, ReaderSHA256: expected.Builds.Reader, ComputeSHA256: expected.Builds.Compute},
		OpenArtifact: func(ctx context.Context, digest string) (io.ReadCloser, error) {
			reads++
			return io.NopCloser(bytes.NewReader(raw[digest])), nil
		},
		// Synthetic test authority only. Actual independent support approval remains external.
		VerifySupport: func(ctx context.Context, binding tradingrecord.ImportPinSupportBinding) error {
			verified++
			if binding.ReportSHA256 != expected.Reports[0] || binding.ProfileID != "synthetic-profile-v1" || binding.TermsSHA256 == "" {
				return errors.New("fixture binding mismatch")
			}
			return nil
		},
	})
	cancel() // process snapshot must not retain its preparation Context
	if err != nil || resolver == nil || reads != 4 || verified != 1 {
		t.Fatal("provider preparation", err)
	}
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) { o.ResolvePins = resolver })
	first, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	nativeCounts(t, h, 1, 3)
	if reads != 4 || verified != 1 {
		t.Fatal("Create reopened/reapproved the release")
	}
	unavailable := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.ResolvePins = func(context.Context, *string) (tradingrecord.ImportPinProfile, error) {
			t.Error("receipt consulted provider")
			return tradingrecord.ImportPinProfile{}, command.ErrUnavailable
		}
	})
	if replay, err := unavailable(h.ctx, request()); err != nil || replay != first {
		t.Fatal("receipt lost provider independence", err)
	}
}

func TestProviderCompositionFailureIsSafeAndReturnsNoResolver(t *testing.T) {
	h := setup(t)
	options := tradingrecord.ImportPinSupplyOptions{ReleaseSHA256: strings.Repeat("a", 64), Inventory: []string{strings.Repeat("a", 64)},
		ActualBuilds:  tradingrecord.ImportPinBuildBindings{ProducerSHA256: strings.Repeat("b", 64), ReaderSHA256: strings.Repeat("c", 64), ComputeSHA256: strings.Repeat("d", 64)},
		OpenArtifact:  func(context.Context, string) (io.ReadCloser, error) { return nil, errors.New("sensitive path") },
		VerifySupport: func(context.Context, tradingrecord.ImportPinSupportBinding) error { return nil },
	}
	resolver, err := tradingrecord.NewImportPinResolver(h.ctx, options)
	if resolver != nil || err != command.ErrUnavailable || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("unsafe provider failure", err)
	}
	ctx, cancel := context.WithCancel(h.ctx)
	cancel()
	resolver, err = tradingrecord.NewImportPinResolver(ctx, options)
	if resolver != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled provider", err)
	}
	nativeCounts(t, h, 0, 0)
	if !reflect.DeepEqual(tradingrecord.ImportPinProfile{}, command.PinProfile{}) {
		t.Fatal("root contract alias changed")
	}
}
