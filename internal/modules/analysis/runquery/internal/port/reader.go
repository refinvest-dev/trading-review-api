// Package port is what the Run queries need from storage inside one snapshot.
package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
)

// Reader is bound to one query transaction. excluded are the ImportSessions whose Runs are blocked.
type Reader interface {
	// RequireSnapshot refuses a transaction whose statements would not see one snapshot.
	RequireSnapshot(ctx context.Context) error
	// FindByID is the owner's Run. found is false when it is absent or owned by someone else.
	FindByID(ctx context.Context, ownerID, runID int64) (run domain.Run, found bool, err error)
	// SessionIDsByBookID are the ImportSessions the Runs of a Book were admitted from.
	SessionIDsByBookID(ctx context.Context, ownerID, bookID int64) ([]int64, error)
	CountByBookID(ctx context.Context, ownerID, bookID int64, excluded []int64) (int64, error)
	// ListByBookID is ordered by createdAt descending and then by Run ID ascending.
	ListByBookID(ctx context.Context, ownerID, bookID int64, excluded []int64, offset int64, limit int32) ([]domain.Run, error)
	// PublishedResultsByRunIDs has no entry for a Run without a published result.
	PublishedResultsByRunIDs(ctx context.Context, runIDs []int64) (map[int64]domain.PublishedResult, error)
}

// Tx runs one query transaction with the Analysis reader and the Record access of the same snapshot.
type Tx func(context.Context, func(context.Context, Reader, record.Access) error) error
