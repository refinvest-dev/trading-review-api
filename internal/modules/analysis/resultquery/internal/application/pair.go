package application

import (
	"context"
	"encoding/json"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

func (s *Service) Pairs(ctx context.Context, q contract.PairsQuery) (contract.PairPage, error) {
	if q.OwnerID <= 0 || q.MetricID != domain.ExposureMetricID || q.Page < 0 || q.Page > contract.MaxPage ||
		q.Size < 1 || q.Size > contract.MaxPageSize {
		return contract.PairPage{}, contract.ErrInvalidArgument
	}

	page := contract.PairPage{Page: q.Page, Size: q.Size}
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, record port.Record) error {
		run, _, err := find(ctx, reader, record.Access, q.OwnerID, q.RunID)
		if err != nil {
			return err
		}
		stored, err := reader.PairPage(ctx, run.ID, q.MetricID, q.Page*int64(q.Size), q.Size)
		if err != nil {
			return err
		}
		// The status of the Metric does not matter: a pair of the result is shown whatever it is.
		count, err := pairCount(stored.Projection, q.MetricID)
		if err != nil {
			return err
		}
		if stored.Total != count {
			return contract.ErrIntegrity
		}
		pairs := make([]contract.Pair, 0, len(stored.Pairs))
		for _, text := range stored.Pairs {
			pair, err := parsePair(text)
			if err != nil {
				return err
			}
			pairs = append(pairs, pair)
		}

		page.RunID, page.Items, page.Total = run.ID, pairs, count
		return nil
	})
	if err != nil {
		return contract.PairPage{}, err
	}

	return page, nil
}

// pairCount is how many pairs the Metric says it has.
func pairCount(projection, metricID string) (int64, error) {
	metric, err := parseMetric(port.Metric{ID: metricID, Projection: projection}, metricID)
	if err != nil {
		return 0, err
	}
	var values struct {
		PairCount *int64 `json:"pairCount"`
	}
	if json.Unmarshal(metric.Values, &values) != nil || values.PairCount == nil {
		return 0, contract.ErrIntegrity
	}

	return *values.PairCount, nil
}

// pairFields are the properties of a public pair. Every pair has all of them.
var pairFields = []string{"lossId", "entryId", "currency", "lossNotional", "entryNotional", "absoluteDelta", "ratio",
	"percentageDelta", "sameInstrument", "sameDirection", "baselineEpisodeCount", "baselineMedian", "baselineRatio",
	"baselineDelta", "baselineReason"}

// parsePair reads a stored pair with exactly its public properties.
func parsePair(text string) (contract.Pair, error) {
	fields, err := strictjson.Object([]byte(text), pairFields...)
	if err != nil || len(fields) != len(pairFields) {
		return contract.Pair{}, contract.ErrIntegrity
	}

	pair := contract.Pair{JSON: json.RawMessage(text)}
	for name, destination := range map[string]*string{
		"lossId": &pair.LossID, "entryId": &pair.EntryID, "currency": &pair.Currency,
	} {
		if json.Unmarshal(fields[name], destination) != nil || *destination == "" {
			return contract.Pair{}, contract.ErrIntegrity
		}
	}

	return pair, nil
}
