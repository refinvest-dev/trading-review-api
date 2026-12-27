package application

import (
	"context"
	"errors"
	"testing"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
)

// parents answers one stored Run whose Book gives the stated error.
type parents struct {
	port.Reader
	analysisaccess.Access
	book error
}

func (parents) RequireSnapshot(context.Context) error { return nil }

func (parents) FindByID(_ context.Context, ownerID, runID int64) (domain.Run, bool, error) {
	return domain.Run{ID: runID, OwnerID: ownerID, BookID: 9, SessionID: 4}, true, nil
}

func (p parents) CheckBook(context.Context, int64, int64) error { return p.book }

// A stored Run has its Book, so a Book that is not there is not reported as an absent result.
func TestParentAnswersOfAStoredRun(t *testing.T) {
	failure := errors.New("database")
	for name, c := range map[string]struct{ book, want error }{
		"missing Book": {analysisaccess.ErrNotFound, contract.ErrIntegrity},
		"deleted Book": {analysisaccess.ErrDeleted, contract.ErrDeleted},
		"corrupt Book": {analysisaccess.ErrIntegrity, contract.ErrIntegrity},
		"read failure": {failure, failure},
	} {
		stored := parents{book: c.book}
		service := New(func(ctx context.Context, fn func(context.Context, port.Reader, port.Record) error) error {
			return fn(ctx, stored, port.Record{Access: stored})
		})
		_, err := service.Review(context.Background(), contract.ReviewQuery{OwnerID: 1, RunID: "7"})
		if !errors.Is(err, c.want) {
			t.Fatal(name, "review", err)
		}
		if _, err := service.Metric(context.Background(), contract.MetricQuery{
			OwnerID: 1, RunID: "7", MetricID: domain.MetricIDs()[0],
		}); !errors.Is(err, c.want) {
			t.Fatal(name, "metric", err)
		}
		if _, err := service.Units(context.Background(), contract.UnitsQuery{OwnerID: 1, RunID: "7", Size: 20}); !errors.Is(err, c.want) {
			t.Fatal(name, "units", err)
		}
		_, err = service.Unit(context.Background(), contract.UnitQuery{OwnerID: 1, RunID: "7", UnitID: "unit"})
		if !errors.Is(err, c.want) {
			t.Fatal(name, "unit", err)
		}
		_, err = service.Pairs(context.Background(), contract.PairsQuery{
			OwnerID: 1, RunID: "7", MetricID: domain.ExposureMetricID, Size: 20})
		if !errors.Is(err, c.want) {
			t.Fatal(name, "pairs", err)
		}
		_, err = service.Evidence(context.Background(), contract.EvidenceQuery{OwnerID: 1, RunID: "7", UnitID: "unit", Size: 20})
		if !errors.Is(err, c.want) {
			t.Fatal(name, "evidence", err)
		}
	}
}

// What a request cannot name is refused before a transaction is opened.
func TestUnknownInputOpensNoTransaction(t *testing.T) {
	service := New(func(context.Context, func(context.Context, port.Reader, port.Record) error) error {
		t.Error("a transaction was opened")
		return nil
	})
	for _, q := range []contract.MetricQuery{
		{OwnerID: 1, RunID: "7", MetricID: "UNKNOWN"}, {OwnerID: 1, RunID: "7"},
		{RunID: "7", MetricID: domain.MetricIDs()[0]},
	} {
		if _, err := service.Metric(context.Background(), q); !errors.Is(err, contract.ErrInvalidArgument) {
			t.Fatal(q, err)
		}
	}
	for _, q := range []contract.UnitsQuery{
		{RunID: "7", Size: 20}, {OwnerID: 1, RunID: "7"}, {OwnerID: 1, RunID: "7", Size: 101},
		{OwnerID: 1, RunID: "7", Size: 20, Page: -1}, {OwnerID: 1, RunID: "7", Size: 20, Page: 1 << 31},
		{OwnerID: 1, RunID: "7", Size: 20, MetricID: "UNKNOWN"}, {OwnerID: 1, RunID: "7", Size: 20, Role: "subject"},
	} {
		if _, err := service.Units(context.Background(), q); !errors.Is(err, contract.ErrInvalidArgument) {
			t.Fatal(q, err)
		}
	}
	exposure := domain.ExposureMetricID
	for _, q := range []contract.PairsQuery{
		{RunID: "7", MetricID: exposure, Size: 20}, {OwnerID: 1, RunID: "7", MetricID: exposure},
		{OwnerID: 1, RunID: "7", MetricID: exposure, Size: 101}, {OwnerID: 1, RunID: "7", MetricID: exposure, Size: 1, Page: -1},
		{OwnerID: 1, RunID: "7", MetricID: exposure, Size: 1, Page: 1 << 31}, {OwnerID: 1, RunID: "7", Size: 20},
		{OwnerID: 1, RunID: "7", MetricID: domain.MetricIDs()[0], Size: 20},
	} {
		if _, err := service.Pairs(context.Background(), q); !errors.Is(err, contract.ErrInvalidArgument) {
			t.Fatal(q, err)
		}
	}
	for _, q := range []contract.EvidenceQuery{
		{RunID: "7", UnitID: "unit", Size: 20}, {OwnerID: 1, RunID: "7", UnitID: "unit"},
		{OwnerID: 1, RunID: "7", UnitID: "unit", Size: 101}, {OwnerID: 1, RunID: "7", UnitID: "unit", Size: 1, Page: -1},
		{OwnerID: 1, RunID: "7", UnitID: "unit", Size: 1, Page: 1 << 31},
	} {
		if _, err := service.Evidence(context.Background(), q); !errors.Is(err, contract.ErrInvalidArgument) {
			t.Fatal(q, err)
		}
	}
	if _, err := service.Unit(context.Background(), contract.UnitQuery{RunID: "7", UnitID: "unit"}); !errors.Is(err,
		contract.ErrInvalidArgument) {
		t.Fatal(err)
	}
	_, err := service.Review(context.Background(), contract.ReviewQuery{RunID: "7"})
	if !errors.Is(err, contract.ErrInvalidArgument) {
		t.Fatal(err)
	}
}
