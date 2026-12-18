//go:build linux || windows

package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSweepRemovesOnlyAbandonedCopies(t *testing.T) {
	w, root := fixtureWorkspace(t)
	held, err := w.Create(t.Context(), testRun)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	// What a killed process leaves: a copy with no lock holder, next to a file of another owner.
	other := strings.Repeat("a", 64)
	directory := filepath.Join(root, "data", other)
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	abandoned := filepath.Join(directory, "payload-"+strings.Repeat("0", 32)+".spool")
	foreign := filepath.Join(directory, "payload-123.spool")
	for _, path := range []string{abandoned, foreign} {
		if err := os.WriteFile(path, []byte("sealed"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := w.Sweep(t.Context())
	if err != nil || removed != 1 {
		t.Fatal(removed, err)
	}
	if _, err := os.Lstat(abandoned); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the abandoned copy remains:", err)
	}
	if _, err := os.Lstat(foreign); err != nil {
		t.Fatal("a file of another owner was removed:", err)
	}
	if files, err := filepath.Glob(filepath.Join(root, "data", testKey, "payload-*.spool")); err != nil || len(files) != 1 {
		t.Fatal("the held copy was removed:", files, err)
	}

	// Closing the last copy leaves no directory behind.
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "data", testKey)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the empty Run directory remains:", err)
	}
}
