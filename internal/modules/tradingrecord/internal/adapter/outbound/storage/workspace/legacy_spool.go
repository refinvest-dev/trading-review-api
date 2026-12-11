package workspace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const resultSpoolDirectory = "refinvest-trading-result-spool"

type spoolRoot struct {
	root *os.Root
	base fs.FileInfo
}

// LegacySpools observes every handed-over Core JVM temp root. The caller must
// supply the complete inventory after draining the old result download writers.
type LegacySpools struct {
	roots []spoolRoot
}

func OpenLegacySpools(tmpRoots []string) (*LegacySpools, error) {
	if len(tmpRoots) == 0 {
		return nil, bookdelete.ErrLegacyCopyUnavailable
	}
	spools := &LegacySpools{roots: make([]spoolRoot, 0, len(tmpRoots))}
	for _, dir := range tmpRoots {
		if !filepath.IsAbs(dir) {
			spools.Close()
			return nil, bookdelete.ErrLegacyCopyUnavailable
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			spools.Close()
			return nil, bookdelete.ErrLegacyCopyUnavailable
		}
		base, err := root.Stat(".")
		if err != nil {
			_ = root.Close()
			spools.Close()
			return nil, bookdelete.ErrLegacyCopyUnavailable
		}
		spools.roots = append(spools.roots, spoolRoot{root: root, base: base})
	}
	return spools, nil
}

func (s *LegacySpools) Close() {
	for _, item := range s.roots {
		_ = item.root.Close()
	}
}

func (s *LegacySpools) Check(ctx context.Context) (bookdelete.CopyResult, error) {
	if len(s.roots) == 0 {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}
	for _, root := range s.roots {
		if err := ctx.Err(); err != nil {
			return bookdelete.CopyNoWork, err
		}
		observed, err := os.Stat(root.root.Name())
		if err != nil || !os.SameFile(root.base, observed) {
			return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
		}
		result, err := root.check()
		if err != nil || result != bookdelete.CopyAbsent {
			return result, err
		}
		observed, err = os.Stat(root.root.Name())
		if err != nil || !os.SameFile(root.base, observed) {
			return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
		}
	}
	return bookdelete.CopyAbsent, nil
}

func (s spoolRoot) check() (bookdelete.CopyResult, error) {
	info, err := s.root.Lstat(resultSpoolDirectory)
	if errors.Is(err, fs.ErrNotExist) {
		return bookdelete.CopyAbsent, nil
	}
	if err != nil || !info.IsDir() {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}

	dir, err := s.root.Open(resultSpoolDirectory)
	if err != nil {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}
	entries, readErr := dir.ReadDir(1)
	closeErr := dir.Close()
	current, statErr := s.root.Lstat(resultSpoolDirectory)
	if closeErr != nil || (readErr != nil && !errors.Is(readErr, io.EOF)) ||
		statErr != nil || !current.IsDir() || !os.SameFile(info, current) {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}
	if len(entries) != 0 || !info.ModTime().Equal(current.ModTime()) {
		return bookdelete.CopyPending, nil
	}
	return bookdelete.CopyAbsent, nil
}
