package composition

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
)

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
