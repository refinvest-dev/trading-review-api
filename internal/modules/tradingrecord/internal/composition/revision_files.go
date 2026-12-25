package composition

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
)

// OpenRevisionFileGuard binds the guard to the workspace that Revision file deletion marks.
func OpenRevisionFileGuard(workspaceRoot string) (revisionfiles.Guard, func(), error) {
	workspaces, err := workspace.Open(workspaceRoot)
	if err != nil {
		return revisionfiles.Guard{}, nil, revisionfiles.ErrUnavailable
	}

	return revisionfiles.Guard{Write: workspaces.WriteRevision, WhenIdle: workspaces.WhenRevisionIdle},
		workspaces.Close, nil
}

// OpenRevisionSpools binds the spools to the same workspace.
func OpenRevisionSpools(workspaceRoot string) (revisionfiles.CreateSpool, func(), error) {
	workspaces, err := workspace.Open(workspaceRoot)
	if err != nil {
		return nil, nil, revisionfiles.ErrUnavailable
	}

	return workspaces.CreateRevisionSpool, workspaces.Close, nil
}
