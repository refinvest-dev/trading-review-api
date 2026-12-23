package workspace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

type ArtifactDirectory struct {
	Key           string
	ObjectPresent bool
}

// PurgeArtifactCopies removes legacy temporary files under the matching Core
// fence. It returns the namespace for inspection of the prepared Go root.
func (s *CoreRawStorage) PurgeArtifactCopies(ctx context.Context, target bookdelete.ArtifactCopyTarget) (ArtifactDirectory, bookdelete.CopyResult, error) {
	key, err := artifactCopyKey(target)
	if err != nil {
		return ArtifactDirectory{}, bookdelete.CopyNoWork, err
	}
	if !s.sameLayout() {
		return ArtifactDirectory{}, bookdelete.CopyNoWork, bookdelete.ErrArtifactWorkspaceUnavailable
	}

	directory := ArtifactDirectory{Key: key}
	result, err := s.workspaces.withDeletedScope(ctx, key, func() (bookdelete.CopyResult, error) {
		result, err := s.workspaces.purgeDirectory(ctx, filepath.Join("data", key))
		if err != nil || result != bookdelete.CopyAbsent {
			return result, err
		}

		var clear bool
		directory.ObjectPresent, clear, err = s.cleanPublishing(ctx, key, target.ObjectKey)
		if err != nil || !clear {
			return storageCopyResult(clear, err)
		}
		empty, err := s.emptyDirectory("staging", false)
		return storageCopyResult(empty, err)
	})
	if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) ||
		errors.Is(err, bookdelete.ErrSessionWorkspaceUnavailable) || !s.sameLayout() {
		return ArtifactDirectory{}, bookdelete.CopyNoWork, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	return directory, result, err
}

func artifactCopyKey(target bookdelete.ArtifactCopyTarget) (string, error) {
	if target.ArtifactID <= 0 || target.SessionID <= 0 {
		return "", bookdelete.ErrIntegrity
	}
	switch target.Kind {
	case bookdelete.RawSlotCopy:
		if target.Role == rawartifact.TradeHistoryRole || target.Role == rawartifact.PositionHistoryRole {
			return scopeKey("RAW:" + strconv.FormatInt(target.SessionID, 10) + ":" + target.Role), nil
		}
	case bookdelete.LegacyArtifactCopy:
		return scopeKey("ARTIFACT:" + strconv.FormatInt(target.ArtifactID, 10)), nil
	}
	return "", bookdelete.ErrIntegrity
}

func (s *CoreRawStorage) cleanPublishing(ctx context.Context, key, original string) (objectPresent, clear bool, err error) {
	name := path.Join("objects", key)
	info, err := s.root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, true, nil
	}
	if err != nil || !info.IsDir() {
		return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	dir, err := s.root.Open(name)
	if err != nil {
		return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	entries, readErr := dir.ReadDir(purgeBatchSize + 1)
	closeErr := dir.Close()
	if closeErr != nil || (readErr != nil && !errors.Is(readErr, io.EOF)) {
		return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
	}

	clear = len(entries) <= purgeBatchSize
	for _, entry := range entries[:min(len(entries), purgeBatchSize)] {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		locator := path.Join(name, entry.Name())
		if !entry.Type().IsRegular() {
			return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
		}
		if locator == original {
			objectPresent = true
			continue
		}
		id, publishing := strings.CutSuffix(entry.Name(), ".publishing")
		if !publishing || !canonicalUUID.MatchString(id) {
			clear = false
			continue
		}
		if err := s.root.Remove(locator); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
		}
		if _, err := s.root.Lstat(locator); !errors.Is(err, fs.ErrNotExist) {
			return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
		}
	}
	current, err := s.root.Lstat(name)
	if err != nil || !current.IsDir() || !os.SameFile(info, current) {
		return false, false, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	return objectPresent, clear, nil
}
