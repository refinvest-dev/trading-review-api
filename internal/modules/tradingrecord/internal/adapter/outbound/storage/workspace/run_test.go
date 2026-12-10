//go:build linux || windows

package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const testRun = "00000000-0000-0000-0000-000000000301"
const testKey = "63a852e849a6fc052dbc91dad52d4a15056376c10994697954ba44cfbae70a1f"

func TestRunPurgeFencesActiveWorkspaceAndResumesInBatches(t *testing.T) {
	w, root := fixtureWorkspace(t)
	path := filepath.Join(root, "data", testKey)
	makeDirectory(t, path)
	for i := range purgeBatchSize + 1 {
		if err := os.WriteFile(filepath.Join(path, fmt.Sprintf("copy-%03d.tmp", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}

	file, err := w.openLock(filepath.Join("control", testKey+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unlock, err := tryExclusiveLock(file)
	if unlock == nil || err != nil {
		t.Fatal("could not hold the workspace lock:", err)
	}

	result, err := w.Purge(t.Context(), testRun)
	unlock()
	if result != bookdelete.RunCopyPending || err != nil {
		t.Fatalf("active workspace did not remain pending: %v, %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(root, "control", testKey+".deleted")); err != nil {
		t.Fatal("new leases were not fenced:", err)
	}
	assertEntryCount(t, path, purgeBatchSize+1)

	result, err = w.Purge(t.Context(), testRun)
	if result != bookdelete.RunCopyPending || err != nil {
		t.Fatalf("partially purged workspace did not remain pending: %v, %v", result, err)
	}
	assertEntryCount(t, path, 1)
	for range 2 {
		result, err = w.Purge(t.Context(), testRun)
		if result != bookdelete.RunCopyAbsent || err != nil {
			t.Fatalf("absent workspace did not confirm: %v, %v", result, err)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("workspace remains:", err)
	}
}

func TestRunPurgeRejectsUnexpectedWorkspaceLayout(t *testing.T) {
	t.Run("missing or replaced data directory", func(t *testing.T) {
		w, root := fixtureWorkspace(t)
		path := filepath.Join(root, "data")
		if err := os.Rename(path, filepath.Join(root, "old-data")); err != nil {
			t.Fatal(err)
		}
		assertWorkspaceUnavailable(t, w)
		makeDirectory(t, path)
		assertWorkspaceUnavailable(t, w)
	})
	t.Run("unexpected directory inside Run", func(t *testing.T) {
		w, root := fixtureWorkspace(t)
		path := filepath.Join(root, "data", testKey)
		makeDirectory(t, path)
		makeDirectory(t, filepath.Join(path, "unexpected"))
		assertWorkspaceUnavailable(t, w)
		assertEntryCount(t, path, 1)
	})
	t.Run("missing layout during preparation", func(t *testing.T) {
		if _, err := Open(t.TempDir()); !errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("cancelled before access", func(t *testing.T) {
		w, root := fixtureWorkspace(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if result, err := w.Purge(ctx, testRun); result != bookdelete.RunCopyNoWork || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled purge: %v, %v", result, err)
		}
		assertEntryCount(t, filepath.Join(root, "control"), 0)
	})
}

func fixtureWorkspace(t *testing.T) (*RunWorkspaces, string) {
	t.Helper()
	root := t.TempDir()
	makeDirectory(t, filepath.Join(root, "control"))
	makeDirectory(t, filepath.Join(root, "data"))
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, root
}

func makeDirectory(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
}

func assertWorkspaceUnavailable(t *testing.T, w *RunWorkspaces) {
	t.Helper()
	result, err := w.Purge(t.Context(), testRun)
	if result != bookdelete.RunCopyNoWork || !errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) {
		t.Fatalf("invalid workspace supplied an outcome: %v, %v", result, err)
	}
}

func assertEntryCount(t *testing.T, path string, expected int) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if len(entries) != expected || err != nil {
		t.Fatalf("expected %d entries, got %d: %v", expected, len(entries), err)
	}
}
