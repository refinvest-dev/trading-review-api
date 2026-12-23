package rawlocal

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

// SessionCopiesAbsent checks the flat staging and discard areas for both
// supported Raw slots. The caller must have blocked candidate admission and
// drained the journal for the Session. Published Objects are checked separately.
func (s *Files) SessionCopiesAbsent(ctx context.Context, id ident.SessionID) (bool, error) {
	if id <= 0 || !s.sameStorageLayout() {
		return false, importartifact.ErrUploadCleanup
	}
	prefixes := [2]string{path.Base(slotDirectory(id, rawartifact.TradeHistoryRole)) + "-",
		path.Base(slotDirectory(id, rawartifact.PositionHistoryRole)) + "-"}
	for _, name := range []string{stagingDir, discardDir} {
		absent, err := s.noSessionEntries(ctx, name, prefixes)
		if err != nil || !absent {
			return false, err
		}
	}
	if !s.sameStorageLayout() {
		return false, importartifact.ErrUploadCleanup
	}
	return true, nil
}

func (s *Files) noSessionEntries(ctx context.Context, name string, prefixes [2]string) (bool, error) {
	dir, err := s.root.Open(name)
	if err != nil {
		return false, importartifact.ErrUploadCleanup
	}
	defer dir.Close()
	start, err := dir.Stat()
	if err != nil || !start.IsDir() {
		return false, importartifact.ErrUploadCleanup
	}
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		entries, err := dir.ReadDir(128)
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), prefixes[0]) || strings.HasPrefix(entry.Name(), prefixes[1]) {
				return false, nil
			}
		}
		if errors.Is(err, io.EOF) {
			current, err := s.root.Lstat(name)
			if err != nil || !current.IsDir() || !os.SameFile(start, current) {
				return false, importartifact.ErrUploadCleanup
			}
			// An unrelated writer can change the flat directory during the scan.
			return start.ModTime().Equal(current.ModTime()), nil
		}
		if err != nil {
			return false, importartifact.ErrUploadCleanup
		}
	}
}
