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

type Workspaces struct {
	root    *os.Root
	base    fs.FileInfo
	control fs.FileInfo
	data    fs.FileInfo
}

const purgeBatchSize = 128

var canonicalUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Open uses the existing Core workspace layout. A missing root or layout does
// not count as proof that its contents were removed.
func Open(rootPath string) (*Workspaces, error) {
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
	return &Workspaces{root: root, base: base, control: control, data: data}, nil
}

func (w *Workspaces) Close() {
	_ = w.root.Close()
}

func (w *Workspaces) PurgeRun(ctx context.Context, runID string) (bookdelete.CopyResult, error) {
	if !canonicalUUID.MatchString(runID) || runID == "00000000-0000-0000-0000-000000000000" {
		return bookdelete.CopyNoWork, bookdelete.ErrIntegrity
	}
	return w.purge(ctx, scopeKey("RUN:"+runID))
}

func scopeKey(identity string) string {
	hash := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(hash[:])
}

func (w *Workspaces) purge(ctx context.Context, key string) (bookdelete.CopyResult, error) {
	return w.withDeletedScope(ctx, key, func() (bookdelete.CopyResult, error) {
		return w.purgeDirectory(ctx, filepath.Join("data", key))
	})
}

func (w *Workspaces) withDeletedScope(ctx context.Context, key string, clean func() (bookdelete.CopyResult, error)) (bookdelete.CopyResult, error) {
	if err := ctx.Err(); err != nil {
		return bookdelete.CopyNoWork, err
	}
	if !w.sameLayout() {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}

	if err := w.markDeleted(filepath.Join("control", key+".deleted")); err != nil {
		return bookdelete.CopyNoWork, err
	}

	file, err := w.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	defer file.Close()

	unlock, err := tryExclusiveLock(file)
	if err != nil {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	if unlock == nil {
		return bookdelete.CopyPending, nil
	}
	defer unlock()

	result, err := clean()
	if result == bookdelete.CopyAbsent && !w.sameLayout() {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	return result, err
}

func (w *Workspaces) sameLayout() bool {
	base, baseErr := os.Stat(w.root.Name())
	control, controlErr := w.root.Lstat("control")
	data, dataErr := w.root.Lstat("data")
	return baseErr == nil && controlErr == nil && dataErr == nil &&
		os.SameFile(w.base, base) && control.IsDir() && data.IsDir() &&
		os.SameFile(w.control, control) && os.SameFile(w.data, data)
}

func (w *Workspaces) markDeleted(marker string) error {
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

func (w *Workspaces) openLock(path string) (*os.File, error) {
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

func (w *Workspaces) purgeDirectory(ctx context.Context, path string) (bookdelete.CopyResult, error) {
	return purgeFlatDirectory(ctx, w.root, path, nil)
}

func purgeFlatDirectory(ctx context.Context, root *os.Root, directoryPath string, recognize func(string) bool) (bookdelete.CopyResult, error) {
	if err := ctx.Err(); err != nil {
		return bookdelete.CopyNoWork, err
	}
	info, err := root.Lstat(directoryPath)
	if errors.Is(err, fs.ErrNotExist) {
		return bookdelete.CopyAbsent, nil
	}
	if err != nil || !info.IsDir() {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}

	directory, err := root.Open(directoryPath)
	if err != nil {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	entries, readErr := directory.ReadDir(purgeBatchSize + 1)
	closeErr := directory.Close()
	if closeErr != nil || readErr != nil && !errors.Is(readErr, io.EOF) {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}

	pending := len(entries) > purgeBatchSize
	for _, entry := range entries[:min(len(entries), purgeBatchSize)] {
		if err := ctx.Err(); err != nil {
			return bookdelete.CopyNoWork, err
		}
		name := filepath.Join(directoryPath, entry.Name())
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
		}
		if recognize != nil && !recognize(entry.Name()) {
			pending = true
			continue
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
		}
	}
	if pending {
		return bookdelete.CopyPending, nil
	}
	if err := ctx.Err(); err != nil {
		return bookdelete.CopyNoWork, err
	}
	if err := root.Remove(directoryPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	if _, err := root.Lstat(directoryPath); !errors.Is(err, fs.ErrNotExist) {
		return bookdelete.CopyNoWork, bookdelete.ErrRunWorkspaceUnavailable
	}
	return bookdelete.CopyAbsent, nil
}
