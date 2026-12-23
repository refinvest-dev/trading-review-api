package application

import (
	"context"
	"errors"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
)

// stored answers one Run whose parents give the stated error.
type stored struct {
	port.Reader
	record.Access
	book error
}

func (stored) RequireSnapshot(context.Context) error { return nil }

func (stored) FindByID(_ context.Context, ownerID, runID int64) (domain.Run, bool, error) {
	return domain.Run{ID: runID, OwnerID: ownerID, BookID: 9, SessionID: 4}, true, nil
}

func (s stored) CheckBook(context.Context, int64, int64) error { return s.book }

// A stored Run has its Book, so a Book that is not there is not reported as an absent Run.
func TestParentAnswersOfAStoredRun(t *testing.T) {
	failure := errors.New("database")
	for name, c := range map[string]struct{ book, want error }{
		"missing Book": {record.ErrNotFound, query.ErrIntegrity},
		"deleted Book": {record.ErrDeleted, query.ErrDeleted},
		"corrupt Book": {record.ErrIntegrity, query.ErrIntegrity},
		"read failure": {failure, failure},
	} {
		parents := stored{book: c.book}
		service := New(func(ctx context.Context, fn func(context.Context, port.Reader, record.Access) error) error {
			return fn(ctx, parents, parents)
		})
		if _, err := service.Get(context.Background(), query.GetQuery{OwnerID: 1, RunID: "7"}); !errors.Is(err, c.want) {
			t.Fatal(name, err)
		}
	}
}
