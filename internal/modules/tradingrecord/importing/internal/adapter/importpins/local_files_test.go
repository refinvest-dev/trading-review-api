package importpins

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestDirectoryHandleRejectsLeafPathsAndTracksRenamedRoot(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "original")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "value"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := openInstallationDirectory(supplyContext(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, name := range []string{"..", "../value", `..\value`, "a/b", "a:b", "", "."} {
		if r, err := d.OpenRegular(supplyContext(t), name); err == nil {
			r.Close()
			t.Fatal("path escaped leaf boundary", name)
		}
	}
	if err := os.Rename(dir, filepath.Join(root, "retained")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "value"), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := d.OpenRegular(supplyContext(t), "value")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readInstallation(supplyContext(t), r, 100)
	if err != nil || raw != "original" {
		t.Fatal("root was reopened by path", err, raw)
	}
}

func TestApprovalReadBudgetAndClose(t *testing.T) {
	for _, n := range []int{maxApprovalBytes, maxApprovalBytes + 1} {
		closed := false
		r := supplyReader{Reader: strings.NewReader(strings.Repeat(" ", n)), close: func() error { closed = true; return nil }}
		raw, err := readInstallation(context.Background(), r, maxApprovalBytes)
		if !closed {
			t.Fatal("stream not closed")
		}
		if n == maxApprovalBytes {
			if err != nil || len(raw) != n {
				t.Fatal(err)
			}
		} else if !errors.Is(err, pinport.ErrBudget) {
			t.Fatal("byte excess category", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	closed := false
	_, err := readInstallation(ctx, supplyReader{Reader: strings.NewReader(""), close: func() error { closed = true; return nil }}, maxApprovalBytes)
	if !closed || !errors.Is(err, context.Canceled) {
		t.Fatal("cancel close", err)
	}
}

func TestInventoryReadUsesOnlyCountPlusOne(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 40; i++ {
		if err := os.WriteFile(filepath.Join(dir, strings.Repeat("a", i+1)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := openInstallationDirectory(supplyContext(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	names, err := d.Names(maxSupplyArtifacts + 1)
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if len(names) != maxSupplyArtifacts+1 {
		t.Fatal("unbounded or truncated enumeration", len(names))
	}
}
