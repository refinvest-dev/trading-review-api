//go:build !windows && !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package rawlocal

import (
	"io/fs"
	"os"
)

const nativePublicationLock = false

func tryPublicationLock(*os.File) (bool, error) { return false, fs.ErrInvalid }
