package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestLegacySpoolsRejectMissingCoverageAndWrongLayout(t *testing.T) {
	if _, err := OpenLegacySpools(nil); !errors.Is(err, bookdelete.ErrLegacyCopyUnavailable) {
		t.Fatalf("empty inventory was accepted: %v", err)
	}
	root := t.TempDir()
	missing := filepath.Join(root, "missing-temp-root")
	if _, err := OpenLegacySpools([]string{root, missing}); !errors.Is(err, bookdelete.ErrLegacyCopyUnavailable) {
		t.Fatalf("missing parent counted as an absent spool: %v", err)
	}
	spools, err := OpenLegacySpools([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spools.Close)
	if err := os.WriteFile(filepath.Join(root, resultSpoolDirectory), nil, 0600); err != nil {
		t.Fatal(err)
	}
	result, err := spools.Check(t.Context())
	if result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrLegacyCopyUnavailable) {
		t.Fatalf("unexpected spool layout yielded proof: %v, %v", result, err)
	}
}
