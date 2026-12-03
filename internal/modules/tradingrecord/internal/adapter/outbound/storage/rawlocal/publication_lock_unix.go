//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package rawlocal

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

const nativePublicationLock = true

func tryPublicationLock(file *os.File) (bool, error) {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
		return false, nil
	}
	return err == nil, err
}
