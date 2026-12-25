package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
)

// These serve writers of copies derived from a Revision. They use the lock and deletion marker of the
// Revision scope, which RevisionFiles.Purge takes before it removes anything.

// WriteRevision holds the shared lock of the Revision and refuses one whose deletion already started.
func (w *Workspaces) WriteRevision(ctx context.Context, revisionID string) (revisionfiles.Lease, error) {
	lease, err := w.leaseRevision(ctx, revisionID)
	if err != nil {
		return nil, err
	}

	return lease, nil
}

func (w *Workspaces) leaseRevision(ctx context.Context, revisionID string) (*revisionLease, error) {
	control, key, err := w.revisionLock(ctx, revisionID)
	if err != nil {
		return nil, err
	}

	lease := &revisionLease{workspaces: w, key: key, control: control}
	lease.unlock, err = trySharedLock(control)
	if err != nil {
		_ = control.Close()
		return nil, revisionfiles.ErrUnavailable
	}
	if lease.unlock == nil {
		// The purge holds it, or a sweep does for a moment; only the marker tells them apart.
		err := lease.Check()
		_ = control.Close()
		if err == nil {
			err = revisionfiles.ErrUnavailable
		}
		return nil, err
	}

	if err := lease.Check(); err != nil {
		_ = lease.Close()
		return nil, err
	}

	return lease, nil
}

// WhenRevisionIdle runs clean while this process holds the exclusive lock of the Revision.
func (w *Workspaces) WhenRevisionIdle(ctx context.Context, revisionID string, clean func() error) (bool, error) {
	control, _, err := w.revisionLock(ctx, revisionID)
	if err != nil {
		return false, err
	}
	defer control.Close()

	unlock, err := tryExclusiveLock(control)
	if err != nil {
		return false, revisionfiles.ErrUnavailable
	}
	if unlock == nil {
		return false, nil
	}
	defer unlock()

	return true, clean()
}

func (w *Workspaces) revisionLock(ctx context.Context, revisionID string) (*os.File, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if !canonicalUUID.MatchString(revisionID) || !w.sameLayout() {
		return nil, "", revisionfiles.ErrUnavailable
	}

	key := scopeKey("REVISION:" + revisionID)
	control, err := w.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		return nil, "", revisionfiles.ErrUnavailable
	}

	return control, key, nil
}

type revisionLease struct {
	workspaces *Workspaces
	key        string
	control    *os.File
	unlock     func()
}

func (l *revisionLease) Check() error {
	if !l.workspaces.sameLayout() {
		return revisionfiles.ErrUnavailable
	}
	_, err := l.workspaces.root.Lstat(filepath.Join("control", l.key+".deleted"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err == nil:
		return revisionfiles.ErrDeleted
	default:
		return revisionfiles.ErrUnavailable
	}
}

func (l *revisionLease) Close() error {
	if l.control == nil {
		return nil
	}
	l.unlock()
	err := l.control.Close()
	l.control = nil
	if err != nil {
		return revisionfiles.ErrUnavailable
	}

	return nil
}
