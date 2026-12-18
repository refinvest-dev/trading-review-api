package workspace

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

const compatibleLocks = true

func tryExclusiveLock(file *os.File) (func(), error) {
	handle := windows.Handle(file.Fd())
	// FileChannel locks bytes [0, Long.MAX_VALUE).
	const lengthLow, lengthHigh = 0xffffffff, 0x7fffffff
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	var offset windows.Overlapped
	if err := windows.LockFileEx(handle, flags, 0, lengthLow, lengthHigh, &offset); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, nil
		}
		return nil, err
	}
	return func() {
		_ = windows.UnlockFileEx(handle, 0, lengthLow, lengthHigh, &offset)
	}, nil
}

// trySharedLock returns nil without an error while another holder owns the exclusive lock.
func trySharedLock(file *os.File) (func(), error) {
	handle := windows.Handle(file.Fd())
	const lengthLow, lengthHigh = 0xffffffff, 0x7fffffff

	var offset windows.Overlapped
	if err := windows.LockFileEx(handle, windows.LOCKFILE_FAIL_IMMEDIATELY, 0, lengthLow, lengthHigh, &offset); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, nil
		}
		return nil, err
	}

	return func() {
		_ = windows.UnlockFileEx(handle, 0, lengthLow, lengthHigh, &offset)
	}, nil
}
