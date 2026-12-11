//go:build linux || windows

package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestRevisionPurgeUsesCoreLockForArtifactFiles(t *testing.T) {
	ws, workspaceRoot := fixtureWorkspace(t)
	artifactRoot := t.TempDir()
	const revision = "00000000-0000-0000-0000-000000000501"
	revisionDir := filepath.Join(artifactRoot, revision)
	makeDirectory(t, revisionDir)
	build := filepath.Join(revisionDir, ".building-018.tmp")
	if err := os.WriteFile(build, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := OpenRevisionFiles(artifactRoot, workspaceRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.Close)

	key := scopeKey("REVISION:" + revision)
	file, err := ws.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unlock, err := tryExclusiveLock(file)
	if err != nil || unlock == nil {
		t.Fatal("could not hold the Core lock:", err)
	}

	result, err := files.Purge(t.Context(), revision)
	unlock()
	if result != bookdelete.CopyPending || err != nil {
		t.Fatalf("busy Revision did not stay pending: %v, %v", result, err)
	}
	if _, err := os.Stat(build); err != nil {
		t.Fatal("active Revision file was removed:", err)
	}
	if result, err := files.Purge(t.Context(), revision); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("Revision absence was not verified after unlock: %v, %v", result, err)
	}
	if _, err := os.Lstat(revisionDir); !os.IsNotExist(err) {
		t.Fatal("Revision directory remains:", err)
	}
}
