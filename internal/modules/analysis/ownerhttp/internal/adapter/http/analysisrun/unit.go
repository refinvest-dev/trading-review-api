package analysisrun

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
)

func (h *Handler) units(
	ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
) {
	var input resultquery.UnitsQuery
	page, err := readAs(ctx, request, h.options.Access.ListUnits,
		func(ctx context.Context, owner int64) (resultquery.UnitPage, error) {
			var err error
			if input, err = readUnitsQuery(r, id); err != nil {
				return resultquery.UnitPage{}, err
			}
			input.OwnerID = owner

			return h.options.ListUnits(ctx, input)
		})
	var response unitPageResponse
	if err == nil {
		response, err = toUnitPage(page, input)
	}
	if err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}

	writeJSON(ctx, w, r, http.StatusOK, response)
}

// readUnitsQuery checks the form of the query. An empty filter names no Metric or role, and is not the absence of
// the filter.
func readUnitsQuery(r *http.Request, run string) (resultquery.UnitsQuery, error) {
	page, size, filters, ok := httpinput.FilteredPagination(r.URL.RawQuery, "metricId", "membershipRole")
	if !ok || !canonicalPath(r) || !bodiless(r) || r.URL.ForceQuery && r.URL.RawQuery == "" {
		return resultquery.UnitsQuery{}, resultquery.ErrInvalidArgument
	}
	for _, value := range filters {
		if value == "" {
			return resultquery.UnitsQuery{}, resultquery.ErrInvalidArgument
		}
	}

	return resultquery.UnitsQuery{
		RunID: run, MetricID: filters["metricId"], Role: filters["membershipRole"], Page: page, Size: size,
	}, nil
}

// unit takes the ID as the path spells it. A unit ID is an opaque text of Compute, so unlike the other IDs it may
// need an escape.
func (h *Handler) unit(escaped string) operation {
	return func(
		ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
	) {
		unitID, err := url.PathUnescape(escaped)
		if err != nil {
			writeError(w, r, traceID(ctx), resultquery.ErrInvalidArgument)
			return
		}
		unit, err := readAs(ctx, request, h.options.Access.GetUnit,
			func(ctx context.Context, owner int64) (resultquery.Unit, error) {
				if !bodiless(r) || r.URL.RawQuery != "" || r.URL.ForceQuery {
					return resultquery.Unit{}, resultquery.ErrInvalidArgument
				}

				return h.options.GetUnit(ctx, resultquery.UnitQuery{OwnerID: owner, RunID: id, UnitID: unitID})
			})
		if err == nil && unit.ID != unitID {
			err = resultquery.ErrIntegrity
		}
		var response unitResponse
		if err == nil {
			response, err = toUnit(unit, id)
		}
		if err != nil {
			writeError(w, r, traceID(ctx), err)
			return
		}

		writeJSON(ctx, w, r, http.StatusOK, response)
	}
}

// unitResponse is ReviewUnit. A nullable value the unit does not have is null.
type unitResponse struct {
	ID                   string            `json:"id"`
	RunID                string            `json:"analysisRunId"`
	Type                 string            `json:"type"`
	InstrumentIDs        []string          `json:"instrumentIds"`
	Direction            string            `json:"direction"`
	OpenedAt             *string           `json:"openedAt"`
	ClosedAt             *string           `json:"closedAt"`
	InitialQuantity      *quantityResponse `json:"initialQuantity"`
	InitialNotional      *moneyResponse    `json:"initialNotional"`
	Outcome              outcomeResponse   `json:"outcome"`
	ReconstructionStatus string            `json:"reconstructionStatus"`
	ReconciliationStatus string            `json:"reconciliationStatus"`
	Capability           []string          `json:"capability"`
	DataQuality          []string          `json:"dataQuality"`
}

// outcomeResponse has no gross or venue PnL and no fees: a published unit does not hold them (ADR-106).
type outcomeResponse struct {
	Classification   string         `json:"classification"`
	NetTradingPnl    *moneyResponse `json:"netTradingPnl"`
	FundingTreatment string         `json:"fundingTreatment"`
}

type quantityResponse struct {
	Value       string `json:"value"`
	SourceScale int64  `json:"sourceScale"`
}

type moneyResponse struct {
	Amount      string `json:"amount"`
	Currency    string `json:"currency"`
	SourceScale int64  `json:"sourceScale"`
}

type unitPageResponse struct {
	Items []unitResponse `json:"items"`
	Page  int64          `json:"page"`
	Size  int32          `json:"size"`
	Total int64          `json:"total"`
}

// toUnitPage checks the whole page, so that a short one is not sent as if it were complete.
func toUnitPage(page resultquery.UnitPage, input resultquery.UnitsQuery) (unitPageResponse, error) {
	expected := min(int64(input.Size), max(page.Total-input.Page*int64(input.Size), 0))
	if strconv.FormatInt(page.RunID, 10) != input.RunID || page.Page != input.Page || page.Size != input.Size ||
		page.Total < 0 || int64(len(page.Items)) != expected {
		return unitPageResponse{}, resultquery.ErrIntegrity
	}

	items := make([]unitResponse, 0, len(page.Items))
	for _, unit := range page.Items {
		item, err := toUnit(unit, input.RunID)
		if err != nil {
			return unitPageResponse{}, err
		}
		items = append(items, item)
	}

	return unitPageResponse{Items: items, Page: page.Page, Size: page.Size, Total: page.Total}, nil
}

// toUnit refuses a unit the public schema cannot carry.
func toUnit(unit resultquery.Unit, run string) (unitResponse, error) {
	if strconv.FormatInt(unit.RunID, 10) != run || unit.ID == "" || unit.Type == "" || unit.InstrumentID == "" ||
		unit.Direction == "" || unit.OutcomeClassification == "" || unit.ReconstructionStatus == "" ||
		unit.ReconciliationStatus == "" || unit.Capability == nil || unit.ExclusionReasons == nil {
		return unitResponse{}, resultquery.ErrIntegrity
	}

	return unitResponse{
		ID:              unit.ID,
		RunID:           run,
		Type:            unit.Type,
		InstrumentIDs:   []string{unit.InstrumentID},
		Direction:       unit.Direction,
		OpenedAt:        unit.OpenedAt,
		ClosedAt:        unit.ClosedAt,
		InitialQuantity: (*quantityResponse)(unit.InitialQuantity),
		InitialNotional: (*moneyResponse)(unit.InitialNotional),
		Outcome: outcomeResponse{
			Classification:   unit.OutcomeClassification,
			NetTradingPnl:    (*moneyResponse)(unit.NetTradingPnl),
			FundingTreatment: "EXCLUDED",
		},
		ReconstructionStatus: unit.ReconstructionStatus,
		ReconciliationStatus: unit.ReconciliationStatus,
		Capability:           unit.Capability,
		DataQuality:          unit.ExclusionReasons,
	}, nil
}
