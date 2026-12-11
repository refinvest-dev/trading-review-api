package rawlocal

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

// PrepareOriginalInspection pins the objects directory before any absence can
// be reported. It also recognizes old flat Core locators on a shared mount.
func (s *Files) PrepareOriginalInspection() (func(string) (bool, error), error) {
	objects, err := s.root.Lstat(objectsDir)
	if err != nil || !s.sameStorageLayout() || !objects.IsDir() {
		return nil, importartifact.ErrUploadCleanup
	}

	currentObjects := func() bool {
		current, err := s.root.Lstat(objectsDir)
		return err == nil && current.IsDir() && os.SameFile(objects, current) && s.sameStorageLayout()
	}

	return func(key string) (bool, error) {
		if _, _, valid := objectParts(key); !valid {
			parts := strings.Split(key, "/")
			if len(parts) != 2 || parts[0] != objectsDir || !validComponent(parts[1], 36, true) {
				return false, importartifact.ErrUploadCleanup
			}
		}
		if !currentObjects() {
			return false, importartifact.ErrUploadCleanup
		}
		if dir := path.Dir(key); dir != objectsDir {
			info, err := s.root.Lstat(dir)
			if err == nil && !info.IsDir() || err != nil && !errors.Is(err, fs.ErrNotExist) {
				return false, importartifact.ErrUploadCleanup
			}
		}
		info, err := s.root.Lstat(key)
		if !currentObjects() || err != nil && !errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			return false, importartifact.ErrUploadCleanup
		}

		return err == nil, nil
	}, nil
}
