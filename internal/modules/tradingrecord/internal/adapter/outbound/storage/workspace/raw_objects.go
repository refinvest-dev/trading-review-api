package workspace

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// RawObjectScope accepts the original Core flat locator or a canonical
// locator belonging to this exact Session role or Artifact workspace.
func RawObjectScope(target bookdelete.RawObjectTarget) (scope string, native bool, err error) {
	copy := bookdelete.ArtifactCopyTarget{Kind: bookdelete.RawSlotCopy, ArtifactID: target.ArtifactID,
		SessionID: target.SessionID, Role: target.Role}
	raw, err := artifactCopyKey(copy)
	if err != nil {
		return "", false, err
	}
	copy.Kind = bookdelete.LegacyArtifactCopy
	legacy, err := artifactCopyKey(copy)
	if err != nil {
		return "", false, err
	}
	parts := strings.Split(target.ObjectKey, "/")
	switch {
	case len(parts) == 2 && parts[0] == "objects" && canonicalUUID.MatchString(parts[1]):
		return legacy, false, nil
	case len(parts) == 3 && parts[0] == "objects" && canonicalUUID.MatchString(parts[2]):
		switch parts[1] {
		case raw:
			return raw, true, nil
		case legacy:
			return legacy, false, nil
		}
	}
	return "", false, bookdelete.ErrIntegrity
}

func (s *CoreRawStorage) OriginalPresent(target bookdelete.RawObjectTarget) (bool, error) {
	if _, _, err := RawObjectScope(target); err != nil {
		return false, err
	}
	if !s.sameLayout() {
		return false, bookdelete.ErrRawObjectStorageUnavailable
	}

	if dir := path.Dir(target.ObjectKey); dir != "objects" {
		info, err := s.root.Lstat(dir)
		if err == nil && !info.IsDir() || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, bookdelete.ErrRawObjectStorageUnavailable
		}
	}
	info, err := s.root.Lstat(target.ObjectKey)
	if !s.sameLayout() || err != nil && !errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return false, bookdelete.ErrRawObjectStorageUnavailable
	}

	return err == nil, nil
}

func (s *CoreRawStorage) PurgeOriginal(ctx context.Context, target bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
	scope, _, err := RawObjectScope(target)
	if err != nil {
		return bookdelete.CopyNoWork, err
	}

	result, err := s.workspaces.withDeletedScope(ctx, scope, func() (bookdelete.CopyResult, error) {
		present, err := s.OriginalPresent(target)
		if err != nil || !present {
			return storageCopyResult(!present, err)
		}
		if err := ctx.Err(); err != nil {
			return bookdelete.CopyNoWork, err
		}
		if err := s.root.Remove(target.ObjectKey); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
		}

		present, err = s.OriginalPresent(target)
		return storageCopyResult(!present, err)
	})
	if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) {
		return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
	}
	return result, err
}
