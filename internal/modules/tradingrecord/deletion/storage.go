package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

func PrepareRunCopyPurge(root string) (bookdelete.PurgeRunCopy, func(), error) {
	workspaces, err := workspace.Open(root)
	if err != nil {
		return nil, nil, err
	}
	return workspaces.PurgeRun, workspaces.Close, nil
}

func PrepareSessionCopyPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeSessionCopy, func(), error) {
	legacy, err := workspace.OpenCoreRawStorage(coreRoot)
	if err != nil {
		return nil, nil, err
	}
	native, err := rawlocal.OpenRecovery(goRoot, storageID)
	if err != nil {
		legacy.Close()
		return nil, nil, bookdelete.ErrSessionWorkspaceUnavailable
	}
	closeFiles := func() {
		_ = native.Close()
		legacy.Close()
	}
	purge := func(ctx context.Context, sessionID int64) (bookdelete.CopyResult, error) {
		result, err := legacy.PurgeSession(ctx, sessionID)
		if err != nil || result != bookdelete.CopyAbsent {
			return result, err
		}

		absent, err := native.SessionCopiesAbsent(ctx, ident.SessionID(sessionID))
		if err != nil {
			if ctx.Err() != nil {
				return bookdelete.CopyNoWork, ctx.Err()
			}
			return bookdelete.CopyNoWork, bookdelete.ErrSessionWorkspaceUnavailable
		}
		if !absent {
			return bookdelete.CopyPending, nil
		}
		return bookdelete.CopyAbsent, nil
	}
	return purge, closeFiles, nil
}

func PrepareArtifactCopyPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeArtifactCopy, func(), error) {
	legacy, err := workspace.OpenCoreRawStorage(coreRoot)
	if err != nil {
		return nil, nil, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	native, err := rawlocal.OpenRecovery(goRoot, storageID)
	if err != nil {
		legacy.Close()
		return nil, nil, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	closeFiles := func() {
		_ = native.Close()
		legacy.Close()
	}
	shared, err := native.SharesRoot(legacy.RootIdentity())
	if err != nil {
		closeFiles()
		return nil, nil, bookdelete.ErrArtifactWorkspaceUnavailable
	}
	purge := func(ctx context.Context, target bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
		directory, result, err := legacy.PurgeArtifactCopies(ctx, target)
		if err != nil || result != bookdelete.CopyAbsent {
			return result, err
		}
		present, clear, err := native.InspectArtifactDirectory(directory.Key, target.ObjectKey)
		if err != nil {
			return bookdelete.CopyNoWork, bookdelete.ErrArtifactWorkspaceUnavailable
		}
		if !clear || (!shared && directory.ObjectPresent && present) {
			return bookdelete.CopyPending, nil
		}
		return bookdelete.CopyAbsent, nil
	}
	return purge, closeFiles, nil
}

func PrepareRawObjectPurge(coreRoot, goRoot, storageID string) (bookdelete.PurgeRawObject, func(), error) {
	legacy, err := workspace.OpenCoreRawStorage(coreRoot)
	if err != nil {
		return nil, nil, bookdelete.ErrRawObjectStorageUnavailable
	}
	native, err := rawlocal.OpenRecovery(goRoot, storageID)
	if err != nil {
		legacy.Close()
		return nil, nil, bookdelete.ErrRawObjectStorageUnavailable
	}

	closeFiles := func() {
		_ = native.Close()
		legacy.Close()
	}
	shared, err := native.SharesRoot(legacy.RootIdentity())
	if err != nil {
		closeFiles()
		return nil, nil, bookdelete.ErrRawObjectStorageUnavailable
	}
	inspectNative, err := native.PrepareOriginalInspection()
	if err != nil {
		closeFiles()
		return nil, nil, bookdelete.ErrRawObjectStorageUnavailable
	}

	purge := func(ctx context.Context, target bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		_, nativeLocator, err := workspace.RawObjectScope(target)
		if err != nil {
			return bookdelete.CopyNoWork, err
		}
		legacyPresent, err := legacy.OriginalPresent(target)
		if err != nil {
			return bookdelete.CopyNoWork, err
		}
		nativePresent, err := inspectNative(target.ObjectKey)
		if err != nil {
			return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
		}
		if !shared && nativePresent && (legacyPresent || !nativeLocator) {
			return bookdelete.CopyPending, nil
		}

		if !shared || !nativeLocator {
			result, err := legacy.PurgeOriginal(ctx, target)
			if err != nil || result != bookdelete.CopyAbsent {
				return result, err
			}
		}
		if nativeLocator {
			if err := native.Discard(ctx, target.ObjectKey); err != nil {
				if ctx.Err() != nil {
					return bookdelete.CopyNoWork, ctx.Err()
				}
				return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
			}
		}

		legacyPresent, err = legacy.OriginalPresent(target)
		if err != nil {
			return bookdelete.CopyNoWork, err
		}
		nativePresent, err = inspectNative(target.ObjectKey)
		if err != nil {
			return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
		}
		if legacyPresent || nativePresent {
			return bookdelete.CopyPending, nil
		}

		return bookdelete.CopyAbsent, nil
	}

	return purge, closeFiles, nil
}

type LegacyCopyOptions struct {
	RevisionArtifactRoot string
	// AnalysisInputRoot holds the input files Go builds from a Revision for Compute.
	AnalysisInputRoot   string
	CoreWorkspaceRoot   string
	CoreResultTempRoots []string
}

func PrepareLegacyCopyPurge(options LegacyCopyOptions) (bookdelete.PurgeLegacyCopy, func(), error) {
	revisions, err := workspace.OpenRevisionFiles(
		options.RevisionArtifactRoot, options.AnalysisInputRoot, options.CoreWorkspaceRoot)
	if err != nil {
		return nil, nil, err
	}
	spools, err := workspace.OpenLegacySpools(options.CoreResultTempRoots)
	if err != nil {
		revisions.Close()
		return nil, nil, err
	}
	closeFiles := func() {
		spools.Close()
		revisions.Close()
	}
	purge := func(ctx context.Context, target bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
		switch target.Kind {
		case bookdelete.LegacyRevisionFiles:
			return revisions.Purge(ctx, target.RevisionID)
		case bookdelete.LegacyResultSpool:
			if target.RevisionID == "" {
				return spools.Check(ctx)
			}
		}
		return bookdelete.CopyNoWork, bookdelete.ErrIntegrity
	}
	return purge, closeFiles, nil
}
