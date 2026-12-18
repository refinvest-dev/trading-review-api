//go:build !linux && !windows

package workspace

import (
	"os"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const compatibleLocks = false

func tryExclusiveLock(*os.File) (func(), error) {
	return nil, bookdelete.ErrRunWorkspaceUnavailable
}

func trySharedLock(*os.File) (func(), error) {
	return nil, bookdelete.ErrRunWorkspaceUnavailable
}
