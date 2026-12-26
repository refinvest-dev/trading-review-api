package analysisrun

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
)

func (h *Handler) pairs(metricID string) operation {
	return func(
		ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
	) {
		var input resultquery.PairsQuery
		page, err := readAs(ctx, request, h.options.Access.ListPairs,
			func(ctx context.Context, owner int64) (resultquery.PairPage, error) {
				var err error
				if input, err = readPairsQuery(r, id, metricID); err != nil {
					return resultquery.PairPage{}, err
				}
				input.OwnerID = owner

				return h.options.ListPairs(ctx, input)
			})
		var response pairPageResponse
		if err == nil {
			response, err = toPairPage(page, input)
		}
		if err != nil {
			writeError(w, r, traceID(ctx), err)
			return
		}

		writeJSON(ctx, w, r, http.StatusOK, response)
	}
}

func readPairsQuery(r *http.Request, run, metricID string) (resultquery.PairsQuery, error) {
	page, size, ok := httpinput.ListPagination(r.URL.RawQuery)
	if !ok || !canonicalPath(r) || !bodiless(r) || r.URL.ForceQuery && r.URL.RawQuery == "" {
		return resultquery.PairsQuery{}, resultquery.ErrInvalidArgument
	}

	return resultquery.PairsQuery{RunID: run, MetricID: metricID, Page: page, Size: size}, nil
}

// pairPageResponse is ExposureChangePairPage. A pair keeps the form Compute gave it.
type pairPageResponse struct {
	Items []json.RawMessage `json:"items"`
	Page  int64             `json:"page"`
	Size  int32             `json:"size"`
	Total int64             `json:"total"`
}

// toPairPage checks the whole page, so that a short one is not sent as if it were complete.
func toPairPage(page resultquery.PairPage, input resultquery.PairsQuery) (pairPageResponse, error) {
	expected := min(int64(input.Size), max(page.Total-input.Page*int64(input.Size), 0))
	if strconv.FormatInt(page.RunID, 10) != input.RunID || page.Page != input.Page || page.Size != input.Size ||
		page.Total < 0 || int64(len(page.Items)) != expected {
		return pairPageResponse{}, resultquery.ErrIntegrity
	}

	items := make([]json.RawMessage, 0, len(page.Items))
	for _, pair := range page.Items {
		if pair.LossID == "" || pair.EntryID == "" || pair.Currency == "" || !json.Valid(pair.JSON) {
			return pairPageResponse{}, resultquery.ErrIntegrity
		}
		items = append(items, pair.JSON)
	}

	return pairPageResponse{Items: items, Page: page.Page, Size: page.Size, Total: page.Total}, nil
}
