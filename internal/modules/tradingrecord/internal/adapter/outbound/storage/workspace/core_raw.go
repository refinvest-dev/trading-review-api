package workspace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type CoreRawStorage struct {
	root       *os.Root
	base       fs.FileInfo
	staging    fs.FileInfo
	objects    fs.FileInfo
	workspaces *Workspaces
}

// OpenCoreRawStorage opens the existing Core raw root after its writers are drained.
func OpenCoreRawStorage(rootPath string) (*CoreRawStorage, error) {
	if !filepath.IsAbs(rootPath) {
		return nil, bookdelete.ErrSessionWorkspaceUnavailable
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, bookdelete.ErrSessionWorkspaceUnavailable
	}
	base, baseErr := root.Stat(".")
	staging, stagingErr := root.Lstat("staging")
	objects, objectsErr := root.Lstat("objects")
	workspaces, workErr := openUploadWorkspaces(rootPath, root)
	if baseErr != nil || stagingErr != nil || objectsErr != nil || workErr != nil || !staging.IsDir() || !objects.IsDir() {
		_ = root.Close()
		if workspaces != nil {
			workspaces.Close()
		}
		return nil, bookdelete.ErrSessionWorkspaceUnavailable
	}
	return &CoreRawStorage{root: root, base: base, staging: staging, objects: objects, workspaces: workspaces}, nil
}

func openUploadWorkspaces(rootPath string, root *os.Root) (*Workspaces, error) {
	info, err := root.Lstat("workspaces")
	if err != nil || !info.IsDir() {
		return nil, bookdelete.ErrSessionWorkspaceUnavailable
	}
	workspaces, err := Open(filepath.Join(rootPath, "workspaces"))
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, workspaces.base) {
		workspaces.Close()
		return nil, bookdelete.ErrSessionWorkspaceUnavailable
	}
	return workspaces, nil
}

func (s *CoreRawStorage) Close() {
	s.workspaces.Close()
	_ = s.root.Close()
}

func (s *CoreRawStorage) RootIdentity() fs.FileInfo { return s.base }

func (s *CoreRawStorage) PurgeSession(ctx context.Context, sessionID int64) (bookdelete.CopyResult, error) {
	if sessionID <= 0 {
		return bookdelete.CopyNoWork, bookdelete.ErrIntegrity
	}
	if !s.sameLayout() {
		return bookdelete.CopyNoWork, bookdelete.ErrSessionWorkspaceUnavailable
	}
	key := scopeKey("UPLOADS:" + strconv.FormatInt(sessionID, 10))
	result, err := s.workspaces.purge(ctx, key)
	if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) {
		return bookdelete.CopyNoWork, bookdelete.ErrSessionWorkspaceUnavailable
	}
	if err != nil || result != bookdelete.CopyAbsent {
		return result, err
	}

	// The pre-upgrade spool cannot be attributed to a Session. Do not unlink
	// it or any possible Object reference from the workspace deletion path.
	empty, err := s.emptyDirectory("staging", false)
	if err != nil || !empty {
		return storageCopyResult(empty, err)
	}
	empty, err = s.emptyDirectory(filepath.Join("objects", key), true)
	if err != nil || !s.sameLayout() {
		return bookdelete.CopyNoWork, bookdelete.ErrSessionWorkspaceUnavailable
	}
	return storageCopyResult(empty, nil)
}

func (s *CoreRawStorage) sameLayout() bool {
	base, baseErr := os.Stat(s.root.Name())
	staging, stagingErr := s.root.Lstat("staging")
	objects, objectsErr := s.root.Lstat("objects")
	workspaces, workErr := s.root.Lstat("workspaces")
	return baseErr == nil && stagingErr == nil && objectsErr == nil && workErr == nil &&
		staging.IsDir() && objects.IsDir() && workspaces.IsDir() &&
		os.SameFile(s.base, base) && os.SameFile(s.staging, staging) &&
		os.SameFile(s.objects, objects) && os.SameFile(s.workspaces.base, workspaces) && s.workspaces.sameLayout()
}

func (s *CoreRawStorage) emptyDirectory(name string, allowMissing bool) (bool, error) {
	info, err := s.root.Lstat(name)
	if allowMissing && errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil || !info.IsDir() {
		return false, bookdelete.ErrSessionWorkspaceUnavailable
	}
	dir, err := s.root.Open(name)
	if err != nil {
		return false, bookdelete.ErrSessionWorkspaceUnavailable
	}
	entries, readErr := dir.ReadDir(1)
	closeErr := dir.Close()
	if closeErr != nil || (readErr != nil && !errors.Is(readErr, io.EOF)) {
		return false, bookdelete.ErrSessionWorkspaceUnavailable
	}
	return len(entries) == 0 && errors.Is(readErr, io.EOF), nil
}

func storageCopyResult(absent bool, err error) (bookdelete.CopyResult, error) {
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	if absent {
		return bookdelete.CopyAbsent, nil
	}
	return bookdelete.CopyPending, nil
}
