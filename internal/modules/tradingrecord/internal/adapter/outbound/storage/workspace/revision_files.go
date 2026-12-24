package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// RevisionFiles removes the files of one Revision: its Core workspace copy, its Revision artifacts and the
// analysis input files built from it.
type RevisionFiles struct {
	roots      []fileRoot
	workspaces *Workspaces
}

type fileRoot struct {
	root *os.Root
	base fs.FileInfo
}

var revisionArtifactName = regexp.MustCompile(`^(?:(?:ledgerRevisionContent|reconciliationManifest)-[0-9a-f]{64}\.json|\.building-[0-9]+\.tmp)$`)

// OpenRevisionFiles binds the existing RIA2 root and the analysis input root to the workspace that Core
// uses for Revision readers and writers. That workspace can be on another mount.
func OpenRevisionFiles(artifactRoot, analysisInputRoot, workspaceRoot string) (*RevisionFiles, error) {
	files := &RevisionFiles{}
	for _, path := range []string{artifactRoot, analysisInputRoot} {
		opened, err := openFileRoot(path)
		if err != nil {
			files.closeRoots()
			return nil, err
		}
		files.roots = append(files.roots, opened)
	}
	workspaces, err := Open(workspaceRoot)
	if err != nil {
		files.closeRoots()
		return nil, bookdelete.ErrLegacyCopyUnavailable
	}
	files.workspaces = workspaces
	return files, nil
}

func openFileRoot(path string) (fileRoot, error) {
	if !filepath.IsAbs(path) {
		return fileRoot{}, bookdelete.ErrLegacyCopyUnavailable
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return fileRoot{}, bookdelete.ErrLegacyCopyUnavailable
	}
	base, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return fileRoot{}, bookdelete.ErrLegacyCopyUnavailable
	}
	return fileRoot{root: root, base: base}, nil
}

func (r *RevisionFiles) Close() {
	r.workspaces.Close()
	r.closeRoots()
}

func (r *RevisionFiles) closeRoots() {
	for _, opened := range r.roots {
		_ = opened.root.Close()
	}
}

func (r *RevisionFiles) Purge(ctx context.Context, revisionID string) (bookdelete.CopyResult, error) {
	if !canonicalUUID.MatchString(revisionID) || revisionID == "00000000-0000-0000-0000-000000000000" {
		return bookdelete.CopyNoWork, bookdelete.ErrIntegrity
	}
	if !r.sameRoots() {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}

	key := scopeKey("REVISION:" + revisionID)
	result, err := r.workspaces.withDeletedScope(ctx, key, func() (bookdelete.CopyResult, error) {
		result, err := r.workspaces.purgeDirectory(ctx, filepath.Join("data", key))
		if err != nil || result != bookdelete.CopyAbsent {
			return result, err
		}
		// Both roots name a Revision's files alike.
		for _, opened := range r.roots {
			result, err = purgeFlatDirectory(ctx, opened.root, revisionID, revisionArtifactName.MatchString)
			if err != nil || result != bookdelete.CopyAbsent {
				return result, err
			}
		}
		return bookdelete.CopyAbsent, nil
	})
	if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) || !r.sameRoots() {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}
	return result, err
}

func (r *RevisionFiles) sameRoots() bool {
	for _, opened := range r.roots {
		current, err := os.Stat(opened.root.Name())
		if err != nil || !os.SameFile(opened.base, current) {
			return false
		}
	}
	return true
}
