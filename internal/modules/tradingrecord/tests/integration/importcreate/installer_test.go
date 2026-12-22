package importcreate_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
)

// localInstallation supplies synthetic approval/build fixtures, not deployment evidence.
func localInstallation(t *testing.T) importing.PinInstallationOptions {
	t.Helper()
	root := t.TempDir()
	directory := filepath.Join(root, "artifacts")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	var evidence map[string]any
	for _, kind := range []string{"release", "manifest", "evidence", "terms"} {
		raw, err := os.ReadFile("../../../../../../scripts/testdata/import-pin-supply/" + kind + ".json")
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(raw)
		if err := os.WriteFile(filepath.Join(directory, hex.EncodeToString(digest[:])+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		if kind == "evidence" {
			if err := json.Unmarshal(raw, &evidence); err != nil {
				t.Fatal(err)
			}
		}
	}
	raw, err := os.ReadFile("../../../../../../scripts/testdata/import-pin-supply/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected struct {
		Release string            `json:"releaseSha256"`
		Builds  map[string]string `json:"actualBuilds"`
	}
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	binding := map[string]any{}
	for _, field := range []string{"profileID", "policy", "versionSetJSON", "termsSnapshot", "supportReportSha256"} {
		binding[field] = evidence[field]
	}
	// This is synthetic test authority, not a production approval generator.
	record := map[string]any{"schemaVersion": 1, "approvalID": "synthetic-integration-v1", "expectedReleaseSha256": expected.Release, "buildBindings": evidence["buildBindings"], "approvedBindings": []any{binding}}
	raw, err = json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	approvalFile := filepath.Join(root, "approval.json")
	if err := os.WriteFile(approvalFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	options := importing.PinInstallationOptions{ArtifactDirectory: directory, ApprovalFile: approvalFile, ReleaseSHA256: expected.Release,
		ActualBuilds: command.PinBuildBindings{ProducerSHA256: expected.Builds["producerArtifactSha256"], ReaderSHA256: expected.Builds["readerArtifactSha256"], ComputeSHA256: expected.Builds["computeArtifactSha256"]}}
	return options
}

func TestLocalInstallerFeedsNativeCreateAndOriginalReceipt(t *testing.T) {
	h := setup(t)
	options := localInstallation(t)
	prepare, cancel := context.WithCancel(h.ctx)
	resolver, err := importing.NewInstalledPinResolver(prepare, options)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	create := h.creator(t, func(o *importing.CreationOptions) { o.ResolvePins = resolver })
	first, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	nativeCounts(t, h, 1, 3)
	if err := os.WriteFile(options.ApprovalFile, []byte("invalid replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if replay, err := create(h.ctx, request()); err != nil || replay != first {
		t.Fatal("original receipt consulted files", err)
	}
	if next, err := importing.NewInstalledPinResolver(h.ctx, options); next != nil || err == nil {
		t.Fatal("bad replacement installed")
	}
	nativeCounts(t, h, 1, 3)
}
