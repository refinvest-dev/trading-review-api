package importpins

import (
	"context"
	"io"
	"os"
	"strings"
	"syscall"
)

// Each component is opened relative to the previous retained directory FD.
// O_NOFOLLOW applies at the actual open, not only to a prior Lstat result.
func openInstallationDirectory(ctx context.Context, path string) (installationDirectory, error) {
	if !absoluteLocalPath(path) {
		return nil, ErrSupplyIO
	}
	fd, err := syscall.Open("/", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrSupplyIO
	}
	current := os.NewFile(uintptr(fd), "/")
	for _, component := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if component == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			_ = current.Close()
			return nil, err
		}
		next, openErr := openLinuxComponent(current, component, true)
		closeErr := current.Close()
		if openErr != nil || closeErr != nil {
			if next != nil {
				_ = next.Close()
			}
			return nil, ErrSupplyIO
		}
		current = next
	}
	return &localDirectory{file: current}, nil
}

func openLinuxComponent(parent *os.File, name string, directory bool) (*os.File, error) {
	if !localComponent(name) {
		return nil, ErrSupplyIO
	}
	flags := syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_CLOEXEC
	if directory {
		flags |= syscall.O_DIRECTORY
	}
	fd, err := syscall.Openat(int(parent.Fd()), name, flags, 0)
	if err != nil {
		return nil, ErrSupplyIO
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err != nil || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		_ = file.Close()
		return nil, ErrSupplyIO
	}
	return file, nil
}

func (d *localDirectory) OpenRegular(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return openLinuxComponent(d.file, name, false)
}
