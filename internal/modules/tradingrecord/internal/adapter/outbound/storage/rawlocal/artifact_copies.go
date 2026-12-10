package rawlocal

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

func (s *Files) InspectArtifactDirectory(key, original string) (objectPresent, clear bool, err error) {
	if !validComponent(key, 64, false) || !s.sameStorageLayout() {
		return false, false, importartifact.ErrUploadCleanup
	}
	name := path.Join(objectsDir, key)
	info, err := s.root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) && s.sameStorageLayout() {
		return false, true, nil
	}
	if err != nil || !info.IsDir() {
		return false, false, importartifact.ErrUploadCleanup
	}
	dir, err := s.root.Open(name)
	if err != nil {
		return false, false, importartifact.ErrUploadCleanup
	}
	entries, readErr := dir.ReadDir(2)
	closeErr := dir.Close()
	current, statErr := s.root.Lstat(name)
	if closeErr != nil || (readErr != nil && !errors.Is(readErr, io.EOF)) || statErr != nil ||
		!current.IsDir() || !os.SameFile(info, current) || !s.sameStorageLayout() {
		return false, false, importartifact.ErrUploadCleanup
	}
	if !info.ModTime().Equal(current.ModTime()) {
		return false, false, nil
	}
	switch len(entries) {
	case 0:
		return false, true, nil
	case 1:
		if entries[0].Type().IsRegular() && path.Join(name, entries[0].Name()) == original {
			return true, true, nil
		}
	}
	return false, false, nil
}

// SharesRoot compares the prepared Go storage handle with the other mount.
func (s *Files) SharesRoot(other fs.FileInfo) (bool, error) {
	info, err := s.root.Stat(".")
	if err != nil {
		return false, importartifact.ErrUploadCleanup
	}
	return os.SameFile(info, other), nil
}
