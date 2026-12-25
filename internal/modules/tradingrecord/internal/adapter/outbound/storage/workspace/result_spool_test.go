//go:build linux || windows

package workspace

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

func TestResultSpoolKeepsOnlyCiphertextAndHoldsOffPurge(t *testing.T) {
	w, root := fixtureWorkspace(t)
	spool, err := w.Create(t.Context(), testRun)
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	plain := bytes.Repeat([]byte("synthetic-trade-row;"), 4096)
	// Odd write sizes must not shift the key stream.
	for _, part := range [][]byte{plain[:1], plain[1:4097], plain[4097:]} {
		if _, err := spool.Write(part); err != nil {
			t.Fatal(err)
		}
	}

	files, err := filepath.Glob(filepath.Join(root, "data", testKey, "payload-*.spool"))
	if err != nil || len(files) != 1 {
		t.Fatal("spool file:", files, err)
	}
	sealed, err := os.ReadFile(files[0])
	if err != nil || len(sealed) != len(plain) || bytes.Contains(sealed, []byte("synthetic")) {
		t.Fatal("the copy on disk is not ciphertext", err)
	}

	for range 2 {
		reader, err := spool.Reader()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(reader)
		if closeErr := reader.Close(); err != nil || closeErr != nil || !bytes.Equal(got, plain) {
			t.Fatal("read back differs", err, closeErr)
		}
	}

	if result, err := w.PurgeRun(t.Context(), testRun); result != bookdelete.CopyPending || err != nil {
		t.Fatalf("purge did not wait for the spool: %v, %v", result, err)
	}
	if err := spool.Close(); err != nil {
		t.Fatal(err)
	}
	if err := spool.Close(); err != nil {
		t.Fatal("second close:", err)
	}
	if _, err := os.Lstat(files[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the copy remains:", err)
	}
	if result, err := w.PurgeRun(t.Context(), testRun); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("purge after close: %v, %v", result, err)
	}

	// A Run whose deletion started gets no new copy.
	if _, err := w.Create(t.Context(), testRun); !errors.Is(err, storage.ErrResultSpool) {
		t.Fatal("created after deletion:", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "data", testKey)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the deleted Run directory came back:", err)
	}
}

func TestResultSpoolsOfOneRunShareTheWorkspace(t *testing.T) {
	w, _ := fixtureWorkspace(t)
	first, err := w.Create(t.Context(), testRun)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := w.Create(t.Context(), testRun)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if result, err := w.PurgeRun(t.Context(), testRun); result != bookdelete.CopyPending || err != nil {
		t.Fatalf("one spool is still open: %v, %v", result, err)
	}
}

// A spool lent under a Revision keeps the deletion of its files waiting, and the deletion marker refuses a new one.
func TestRevisionSpoolFollowsTheDeletionOfTheRevision(t *testing.T) {
	w, root := fixtureWorkspace(t)
	const revision = testRun
	spool, err := w.CreateRevisionSpool(t.Context(), revision)
	if err != nil {
		t.Fatal(err)
	}
	plain := bytes.Repeat([]byte("synthetic-result;"), 4096)
	if _, err := spool.Write(plain); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "data", "*", "payload-*.spool"))
	if err != nil || len(files) != 1 {
		t.Fatal("spool file:", files, err)
	}
	if sealed, err := os.ReadFile(files[0]); err != nil || bytes.Contains(sealed, []byte("synthetic")) {
		t.Fatal("the copy on disk is not ciphertext", err)
	}
	reader, err := spool.Reader()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(reader)
	if closeErr := reader.Close(); err != nil || closeErr != nil || !bytes.Equal(got, plain) {
		t.Fatal("read back differs", err, closeErr)
	}

	if ran, err := w.WhenRevisionIdle(t.Context(), revision, func() error { return nil }); ran || err != nil {
		t.Fatal("the Revision counted as idle", ran, err)
	}
	if err := spool.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(files[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the copy remains:", err)
	}
	if ran, err := w.WhenRevisionIdle(t.Context(), revision, func() error { return nil }); !ran || err != nil {
		t.Fatal("the Revision is still held", ran, err)
	}
}
