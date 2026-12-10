//go:build linux || windows

package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestArtifactCopyWaitsForLegacyLockBeforeRemovingPublishingFile(t *testing.T) {
	root := t.TempDir()
	key := scopeKey("RAW:101:TRADE_HISTORY")
	for _, name := range []string{"staging", "workspaces/control", "workspaces/data", "objects/" + key} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	publishing := filepath.Join(root, "objects", key, "00000000-0000-4000-8000-000000000081.publishing")
	if err := os.WriteFile(publishing, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenCoreRawStorage(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	file, err := s.workspaces.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unlock, err := tryExclusiveLock(file)
	if err != nil || unlock == nil {
		t.Fatal("could not hold the legacy lock:", err)
	}

	target := bookdelete.ArtifactCopyTarget{Kind: bookdelete.RawSlotCopy, ArtifactID: 201, SessionID: 101, Role: "TRADE_HISTORY"}
	_, result, err := s.PurgeArtifactCopies(t.Context(), target)
	unlock()
	if err != nil || result != bookdelete.CopyPending {
		t.Fatalf("live Core scope was not left pending: %v, %v", result, err)
	}
	if _, err := os.Stat(publishing); err != nil {
		t.Fatal("publishing file was touched before Core unlocked:", err)
	}
	if _, result, err := s.PurgeArtifactCopies(t.Context(), target); err != nil || result != bookdelete.CopyAbsent {
		t.Fatalf("publishing file was not confirmed absent after unlock: %v, %v", result, err)
	}
	if _, err := os.Lstat(publishing); !os.IsNotExist(err) {
		t.Fatal("publishing file still exists:", err)
	}
}
