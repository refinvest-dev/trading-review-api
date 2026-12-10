package composition

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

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

		absent, err := native.SessionCopiesAbsent(ctx, importing.ID(sessionID))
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
