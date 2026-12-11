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

type RevisionFiles struct {
	root       *os.Root
	base       fs.FileInfo
	workspaces *Workspaces
}

var revisionArtifactName = regexp.MustCompile(`^(?:(?:ledgerRevisionContent|reconciliationManifest)-[0-9a-f]{64}\.json|\.building-[0-9]+\.tmp)$`)

// OpenRevisionFiles binds the existing RIA2 root to the workspace that Core
// uses for Revision readers and writers. That workspace can be on another mount.
func OpenRevisionFiles(artifactRoot, workspaceRoot string) (*RevisionFiles, error) {
	if !filepath.IsAbs(artifactRoot) {
		return nil, bookdelete.ErrLegacyCopyUnavailable
	}
	root, err := os.OpenRoot(artifactRoot)
	if err != nil {
		return nil, bookdelete.ErrLegacyCopyUnavailable
	}
	base, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return nil, bookdelete.ErrLegacyCopyUnavailable
	}
	workspaces, err := Open(workspaceRoot)
	if err != nil {
		_ = root.Close()
		return nil, bookdelete.ErrLegacyCopyUnavailable
	}
	return &RevisionFiles{root: root, base: base, workspaces: workspaces}, nil
}

func (r *RevisionFiles) Close() {
	r.workspaces.Close()
	_ = r.root.Close()
}

func (r *RevisionFiles) Purge(ctx context.Context, revisionID string) (bookdelete.CopyResult, error) {
	if !canonicalUUID.MatchString(revisionID) || revisionID == "00000000-0000-0000-0000-000000000000" {
		return bookdelete.CopyNoWork, bookdelete.ErrIntegrity
	}
	if !r.sameArtifactRoot() {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}

	key := scopeKey("REVISION:" + revisionID)
	result, err := r.workspaces.withDeletedScope(ctx, key, func() (bookdelete.CopyResult, error) {
		result, err := r.workspaces.purgeDirectory(ctx, filepath.Join("data", key))
		if err != nil || result != bookdelete.CopyAbsent {
			return result, err
		}
		return purgeFlatDirectory(ctx, r.root, revisionID, revisionArtifactName.MatchString)
	})
	if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) || !r.sameArtifactRoot() {
		return bookdelete.CopyNoWork, bookdelete.ErrLegacyCopyUnavailable
	}
	return result, err
}

func (r *RevisionFiles) sameArtifactRoot() bool {
	current, err := os.Stat(r.root.Name())
	return err == nil && os.SameFile(r.base, current)
}
