package workspace

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"golang.org/x/sys/unix"
)

func TestRunPurgeRespectsPOSIXSharedLock(t *testing.T) {
	w, _ := fixtureWorkspace(t)
	file, err := w.openLock(filepath.Join("control", testKey+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	// Match the byte range and POSIX lock kind used by Java FileChannel.
	lock := unix.Flock_t{Type: unix.F_RDLCK, Whence: io.SeekStart, Len: 1<<63 - 1}
	if err := unix.FcntlFlock(file.Fd(), unix.F_SETLK, &lock); err != nil {
		t.Fatal(err)
	}
	result, err := w.Purge(t.Context(), testRun)
	if result != bookdelete.RunCopyPending || err != nil {
		t.Fatalf("POSIX reader did not fence purge: %v, %v", result, err)
	}
}
