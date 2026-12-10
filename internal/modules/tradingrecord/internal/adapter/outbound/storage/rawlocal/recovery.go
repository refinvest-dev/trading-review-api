package rawlocal

import (
	"os"
	"path/filepath"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

// OpenRecovery opens an already prepared storage root without provisioning or running a sweep.
func OpenRecovery(rootPath, expectedID string) (*Files, error) {
	if !filepath.IsAbs(rootPath) || !validComponent(expectedID, 36, true) {
		return nil, importartifact.ErrInvalidArgument
	}
	if !nativePublicationLock {
		return nil, importartifact.ErrStorage
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, importartifact.ErrStorage
	}
	files := &Files{root: root, storageID: expectedID}
	if !files.sameStorageLayout() {
		_ = root.Close()
		return nil, importartifact.ErrStorage
	}
	return files, nil
}

func (s *Files) sameStorageLayout() bool {
	opened, err := s.root.Stat(".")
	if err != nil {
		return false
	}
	current, err := os.Stat(s.root.Name())
	if err != nil || !os.SameFile(opened, current) {
		return false
	}

	id, err := readStorageID(s.root)
	if err != nil || id != s.storageID {
		return false
	}
	for _, directory := range []string{objectsDir, stagingDir, discardDir, locksDir} {
		info, err := s.root.Lstat(directory)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}
