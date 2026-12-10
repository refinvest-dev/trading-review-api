package composition

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
)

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
