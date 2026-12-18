package workspace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

var _ storage.SpoolSweeper = (*Workspaces)(nil)

var (
	scopeDirectory = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// spoolName is the name Create gives a copy. Core names its temporary files differently.
	spoolName = regexp.MustCompile(`^payload-[0-9a-f]{32}\.spool$`)
)

// Sweep removes the copies that no receiver holds. A live receiver holds its Run's shared lock, so an exclusive
// lock proves the copies are abandoned; their age is not consulted. Their key was lost with that process.
func (w *Workspaces) Sweep(ctx context.Context) (int, error) {
	if !w.sameLayout() {
		return 0, storage.ErrResultSpool
	}
	data, err := w.root.Open("data")
	if err != nil {
		return 0, storage.ErrResultSpool
	}
	defer data.Close()

	removed := 0
	for {
		entries, readErr := data.ReadDir(purgeBatchSize)
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return removed, err
			}
			if entry.IsDir() && scopeDirectory.MatchString(entry.Name()) {
				n, err := w.sweepScope(entry.Name())
				removed += n
				if err != nil {
					return removed, err
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			return removed, nil
		}
		if readErr != nil {
			return removed, storage.ErrResultSpool
		}
	}
}

func (w *Workspaces) sweepScope(key string) (int, error) {
	directory := filepath.Join("data", key)
	// A directory without a copy is not locked, so a receiver about to create one is not refused.
	if names, err := w.spoolNames(directory); err != nil || len(names) == 0 {
		return 0, err
	}

	control, err := w.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		return 0, storage.ErrResultSpool
	}
	defer control.Close()
	unlock, err := tryExclusiveLock(control)
	if err != nil {
		return 0, storage.ErrResultSpool
	}
	if unlock == nil {
		return 0, nil
	}
	defer unlock()

	names, err := w.spoolNames(directory)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, name := range names {
		if err := w.root.Remove(filepath.Join(directory, name)); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return removed, storage.ErrResultSpool
		}
		removed++
	}
	// Fails harmlessly while the directory holds anything else.
	_ = w.root.Remove(directory)
	return removed, nil
}

// spoolNames returns up to one batch of copies; the next sweep takes the rest.
func (w *Workspaces) spoolNames(path string) ([]string, error) {
	directory, err := w.root.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, storage.ErrResultSpool
	}
	defer directory.Close()

	var names []string
	for len(names) < purgeBatchSize {
		entries, readErr := directory.ReadDir(purgeBatchSize)
		for _, entry := range entries {
			if entry.Type().IsRegular() && spoolName.MatchString(entry.Name()) {
				names = append(names, entry.Name())
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, storage.ErrResultSpool
		}
	}
	return names, nil
}
