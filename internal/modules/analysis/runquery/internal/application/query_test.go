package application

import (
	"context"
	"errors"
	"slices"
	"strings"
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

// headers counts how often the results of a page are asked for.
type headers struct {
	port.Reader
	asked   [][]int64
	results map[int64]domain.PublishedResult
}

func (h *headers) PublishedResultsByRunIDs(_ context.Context, ids []int64) (map[int64]domain.PublishedResult, error) {
	h.asked = append(h.asked, ids)
	return h.results, nil
}

func TestResultsOfAPageAreReadTogether(t *testing.T) {
	published := func(id int64) domain.PublishedResult {
		return domain.PublishedResult{
			ID: id, ResultHash: strings.Repeat("a", 64), EvidenceHash: strings.Repeat("b", 64),
		}
	}
	reader := &headers{results: map[int64]domain.PublishedResult{1: published(11), 3: published(13)}}
	page := []domain.Run{
		{ID: 1, Status: domain.StatusCompleted}, {ID: 2, Status: domain.StatusRunning},
		{ID: 3, Status: domain.StatusCompleted},
	}

	items, err := views(context.Background(), reader, page)
	if err != nil || len(items) != 3 || items[0].Result.ID != 11 || items[1].Result != nil || items[2].Result.ID != 13 {
		t.Fatal(items, err)
	}
	if len(reader.asked) != 1 || !slices.Equal(reader.asked[0], []int64{1, 3}) {
		t.Fatal("results were asked for as", reader.asked)
	}

	// Nothing is asked for a page without a completed Run.
	if _, err := views(context.Background(), reader, page[1:2]); err != nil || len(reader.asked) != 1 {
		t.Fatal(reader.asked, err)
	}

	// One Run without its result refuses the page.
	delete(reader.results, 3)
	if items, err := views(context.Background(), reader, page); !errors.Is(err, query.ErrIntegrity) || items != nil {
		t.Fatal(items, err)
	}
}
