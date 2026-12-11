package composition

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
)

type LegacyCopyOptions struct {
	RevisionArtifactRoot string
	CoreWorkspaceRoot    string
	CoreResultTempRoots  []string
}

func PrepareLegacyCopyPurge(options LegacyCopyOptions) (bookdelete.PurgeLegacyCopy, func(), error) {
	revisions, err := workspace.OpenRevisionFiles(options.RevisionArtifactRoot, options.CoreWorkspaceRoot)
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
