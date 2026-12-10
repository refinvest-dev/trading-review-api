package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type RunWorkspaces struct {
	root    *os.Root
	base    fs.FileInfo
	control fs.FileInfo
	data    fs.FileInfo
}

const purgeBatchSize = 128

var canonicalRunID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Open uses the existing Core workspace layout. A missing root or layout does
// not count as proof that its contents were removed.
func Open(rootPath string) (*RunWorkspaces, error) {
	if !compatibleLocks || !filepath.IsAbs(rootPath) {
		return nil, bookdelete.ErrRunWorkspaceUnavailable
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, bookdelete.ErrRunWorkspaceUnavailable
	}
	base, baseErr := root.Stat(".")
	control, controlErr := root.Lstat("control")
	data, dataErr := root.Lstat("data")
	if baseErr != nil || controlErr != nil || dataErr != nil || !control.IsDir() || !data.IsDir() {
		_ = root.Close()
		return nil, bookdelete.ErrRunWorkspaceUnavailable
	}
	return &RunWorkspaces{root: root, base: base, control: control, data: data}, nil
}

func (w *RunWorkspaces) Close() {
	_ = w.root.Close()
}

func (w *RunWorkspaces) Purge(ctx context.Context, runID string) (bookdelete.RunCopyResult, error) {
	if err := ctx.Err(); err != nil {
		return bookdelete.RunCopyNoWork, err
	}
	if !canonicalRunID.MatchString(runID) || runID == "00000000-0000-0000-0000-000000000000" {
		return bookdelete.RunCopyNoWork, bookdelete.ErrIntegrity
	}
	if !w.sameLayout() {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}

	hash := sha256.Sum256([]byte("RUN:" + runID))
	key := hex.EncodeToString(hash[:])
	if err := w.markDeleted(filepath.Join("control", key+".deleted")); err != nil {
		return bookdelete.RunCopyNoWork, err
	}

	file, err := w.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		return bookdelete.RunCopyNoWork, err
	}
	defer file.Close()

	unlock, err := tryExclusiveLock(file)
	if err != nil {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	if unlock == nil {
		return bookdelete.RunCopyPending, nil
	}
	defer unlock()

	result, err := w.purgeDirectory(ctx, filepath.Join("data", key))
	if result == bookdelete.RunCopyAbsent && !w.sameLayout() {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	return result, err
}

func (w *RunWorkspaces) sameLayout() bool {
	base, baseErr := os.Stat(w.root.Name())
	control, controlErr := w.root.Lstat("control")
	data, dataErr := w.root.Lstat("data")
	return baseErr == nil && controlErr == nil && dataErr == nil &&
		os.SameFile(w.base, base) && control.IsDir() && data.IsDir() &&
		os.SameFile(w.control, control) && os.SameFile(w.data, data)
}

func (w *RunWorkspaces) markDeleted(marker string) error {
	file, err := w.root.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		err = file.Close()
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return bookdelete.ErrRunWorkspaceUnavailable
	}
	info, err := w.root.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		return bookdelete.ErrRunWorkspaceUnavailable
	}
	return nil
}

func (w *RunWorkspaces) openLock(path string) (*os.File, error) {
	info, err := w.root.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return nil, bookdelete.ErrRunWorkspaceUnavailable
	}
	file, err := w.root.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, bookdelete.ErrRunWorkspaceUnavailable
	}
	info, err = w.root.Lstat(path)
	opened, statErr := file.Stat()
	if err != nil || statErr != nil || !info.Mode().IsRegular() || !os.SameFile(info, opened) {
		_ = file.Close()
		return nil, bookdelete.ErrRunWorkspaceUnavailable
	}
	return file, nil
}

func (w *RunWorkspaces) purgeDirectory(ctx context.Context, path string) (bookdelete.RunCopyResult, error) {
	if err := ctx.Err(); err != nil {
		return bookdelete.RunCopyNoWork, err
	}
	info, err := w.root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return bookdelete.RunCopyAbsent, nil
	}
	if err != nil || !info.IsDir() {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}

	directory, err := w.root.Open(path)
	if err != nil {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	entries, readErr := directory.ReadDir(purgeBatchSize + 1)
	closeErr := directory.Close()
	if closeErr != nil || readErr != nil && !errors.Is(readErr, io.EOF) {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}

	for _, entry := range entries[:min(len(entries), purgeBatchSize)] {
		if err := ctx.Err(); err != nil {
			return bookdelete.RunCopyNoWork, err
		}
		name := filepath.Join(path, entry.Name())
		info, err := w.root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
		}
		if err := w.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
		}
	}
	if len(entries) > purgeBatchSize {
		return bookdelete.RunCopyPending, nil
	}
	if err := ctx.Err(); err != nil {
		return bookdelete.RunCopyNoWork, err
	}
	if err := w.root.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	if _, err := w.root.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return bookdelete.RunCopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	return bookdelete.RunCopyAbsent, nil
}
