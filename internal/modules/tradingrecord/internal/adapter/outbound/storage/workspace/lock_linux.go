package workspace

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

const compatibleLocks = true

func tryExclusiveLock(file *os.File) (func(), error) {
	// Linux NIO uses POSIX fcntl locks. OFD locks conflict with those locks
	// and with other open descriptions in this process.
	lock := unix.Flock_t{Type: unix.F_WRLCK, Whence: io.SeekStart}
	if err := unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lock); err != nil {
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EACCES) {
			return nil, nil
		}
		return nil, err
	}
	return func() {
		lock.Type = unix.F_UNLCK
		_ = unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lock)
	}, nil
}

// trySharedLock returns nil without an error while another holder owns the exclusive lock.
func trySharedLock(file *os.File) (func(), error) {
	lock := unix.Flock_t{Type: unix.F_RDLCK, Whence: io.SeekStart}
	if err := unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lock); err != nil {
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EACCES) {
			return nil, nil
		}
		return nil, err
	}

	return func() {
		lock.Type = unix.F_UNLCK
		_ = unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lock)
	}, nil
}
