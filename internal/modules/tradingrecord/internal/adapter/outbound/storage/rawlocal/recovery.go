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
	id, err := readStorageID(root)
	if err != nil || id != expectedID {
		_ = root.Close()
		return nil, importartifact.ErrStorage
	}
	for _, directory := range []string{objectsDir, stagingDir, discardDir, locksDir} {
		info, err := root.Lstat(directory)
		if err != nil || !info.IsDir() {
			_ = root.Close()
			return nil, importartifact.ErrStorage
		}
	}
	return &Files{root: root, storageID: id}, nil
}
