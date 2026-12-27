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

// evidence takes the ID of the unit as the path spells it, as unit does.
func (h *Handler) evidence(escaped string) operation {
	return func(
		ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
	) {
		unitID, err := url.PathUnescape(escaped)
		if err != nil {
			writeError(w, r, traceID(ctx), resultquery.ErrInvalidArgument)
			return
		}
		var input resultquery.EvidenceQuery
		page, err := readAs(ctx, request, h.options.Access.GetUnitEvidence,
			func(ctx context.Context, owner int64) (resultquery.EvidencePage, error) {
				page, size, ok := httpinput.ListPagination(r.URL.RawQuery)
				if !ok || !bodiless(r) || r.URL.ForceQuery && r.URL.RawQuery == "" {
					return resultquery.EvidencePage{}, resultquery.ErrInvalidArgument
				}
				input = resultquery.EvidenceQuery{OwnerID: owner, RunID: id, UnitID: unitID, Page: page, Size: size}

				return h.options.GetUnitEvidence(ctx, input)
			})
		var response evidencePageResponse
		if err == nil {
			response, err = toEvidencePage(page, input)
		}
		if err != nil {
			writeError(w, r, traceID(ctx), err)
			return
		}

		writeJSON(ctx, w, r, http.StatusOK, response)
	}
}

// evidencePageResponse is ReviewUnitEvidencePage. Size and total count allocations.
type evidencePageResponse struct {
	RunID                 string                       `json:"analysisRunId"`
	UnitID                string                       `json:"reviewUnitId"`
	RevisionID            string                       `json:"ledgerRevisionId"`
	EvidenceSchemaVersion string                       `json:"evidenceSchemaVersion"`
	Memberships           []unitMembershipResponse     `json:"memberships"`
	DirectEvidence        []directEvidenceResponse     `json:"directEvidence"`
	Items                 []allocationEvidenceResponse `json:"items"`
	Page                  int64                        `json:"page"`
	Size                  int32                        `json:"size"`
	Total                 int64                        `json:"total"`
}

type unitMembershipResponse struct {
	MetricID        string  `json:"metricId"`
	Role            string  `json:"role"`
	ExclusionReason *string `json:"exclusionReason"`
}

type directEvidenceResponse struct {
	Record recordResponse    `json:"tradingRecord"`
	Source sourceRowResponse `json:"sourceEvidence"`
}

type allocationEvidenceResponse struct {
	ID         string              `json:"allocationId"`
	Allocation allocationResponse  `json:"allocation"`
	Records    []recordResponse    `json:"records"`
	Source     []sourceRowResponse `json:"sourceEvidence"`
}

type allocationResponse struct {
	RecordID    string           `json:"tradingRecordId"`
	Action      string           `json:"action"`
	Quantity    quantityResponse `json:"allocatedQuantity"`
	Fee         *moneyResponse   `json:"allocatedFee"`
	ReportedPnl *moneyResponse   `json:"allocatedReportedPnl"`
}

type recordResponse struct {
	ID         string            `json:"recordId"`
	Type       string            `json:"recordType"`
	OccurredAt *string           `json:"occurredAt"`
	OpenedAt   *string           `json:"openedAt"`
	ClosedAt   *string           `json:"closedAt"`
	Price      *quantityResponse `json:"price"`
	SourceID   string            `json:"sourceEvidenceSnapshotId"`
}

// sourceRowResponse is SourceEvidenceSnapshot: the retained copy of a row and never the file, its name or address.
type sourceRowResponse struct {
	ID                   string                `json:"id"`
	ArtifactID           string                `json:"artifactId"`
	ArtifactRole         string                `json:"artifactRole"`
	Number               int64                 `json:"sourceRowNumber"`
	Hash                 string                `json:"sourceRowHash"`
	Dialect              string                `json:"dialect"`
	Kind                 string                `json:"evidenceKind"`
	RawAvailability      string                `json:"rawAvailability"`
	RawReparseAvailable  bool                  `json:"rawReparseAvailable"`
	MaskingPolicyVersion string                `json:"maskingPolicyVersion"`
	MaskedTradeID        *string               `json:"maskedTradeId"`
	MaskedOrderID        *string               `json:"maskedOrderId"`
	Fields               []sourceFieldResponse `json:"allowlistedFields"`
	CapturedAt           string                `json:"capturedAt"`
}

type sourceFieldResponse struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// toEvidencePage checks the whole page, so that a short one is not sent as if it were complete.
func toEvidencePage(page resultquery.EvidencePage, input resultquery.EvidenceQuery) (evidencePageResponse, error) {
	expected := min(int64(input.Size), max(page.Total-input.Page*int64(input.Size), 0))
	if strconv.FormatInt(page.RunID, 10) != input.RunID || page.UnitID != input.UnitID || page.RevisionID == "" ||
		page.SchemaVersion == "" || len(page.Memberships) == 0 || page.Page != input.Page || page.Size != input.Size ||
		page.Total < 0 || int64(len(page.Items)) != expected {
		return evidencePageResponse{}, resultquery.ErrIntegrity
	}

	response := evidencePageResponse{
		RunID: input.RunID, UnitID: page.UnitID, RevisionID: page.RevisionID, EvidenceSchemaVersion: page.SchemaVersion,
		Memberships:    make([]unitMembershipResponse, 0, len(page.Memberships)),
		DirectEvidence: []directEvidenceResponse{},
		Items:          make([]allocationEvidenceResponse, 0, len(page.Items)),
		Page:           page.Page, Size: page.Size, Total: page.Total,
	}
	for _, membership := range page.Memberships {
		response.Memberships = append(response.Memberships, unitMembershipResponse(membership))
	}
	if direct := page.Direct; direct != nil {
		response.DirectEvidence = append(response.DirectEvidence,
			directEvidenceResponse{Record: toRecord(direct.Record), Source: toSourceRow(direct.Row)})
	}
	for _, item := range page.Items {
		// The contract gives an allocation three records and one to three rows.
		if len(item.Records) != 3 || len(item.Rows) < 1 || len(item.Rows) > 3 {
			return evidencePageResponse{}, resultquery.ErrIntegrity
		}
		response.Items = append(response.Items, toAllocationEvidence(item))
	}

	return response, nil
}

func toAllocationEvidence(item resultquery.AllocationEvidence) allocationEvidenceResponse {
	response := allocationEvidenceResponse{
		ID: item.ID,
		Allocation: allocationResponse{
			RecordID: item.ExecutionID, Action: item.Action, Quantity: quantityResponse(item.Quantity),
			Fee: (*moneyResponse)(item.Fee), ReportedPnl: (*moneyResponse)(item.ReportedPnl),
		},
	}
	for _, record := range item.Records {
		response.Records = append(response.Records, toRecord(record))
	}
	for _, row := range item.Rows {
		response.Source = append(response.Source, toSourceRow(row))
	}

	return response
}

func toRecord(record resultquery.EvidenceRecord) recordResponse {
	return recordResponse{
		ID: record.ID, Type: record.Type, OccurredAt: record.OccurredAt, OpenedAt: record.OpenedAt,
		ClosedAt: record.ClosedAt, Price: (*quantityResponse)(record.Price), SourceID: record.RowID,
	}
}

func toSourceRow(row resultquery.SourceRow) sourceRowResponse {
	response := sourceRowResponse{
		ID: row.ID, ArtifactID: row.ArtifactID, ArtifactRole: row.ArtifactRole, Number: row.Number, Hash: row.Hash,
		Dialect: row.Dialect, Kind: "RETAINED_SNAPSHOT", RawAvailability: "AVAILABLE",
		RawReparseAvailable: row.RawReparseAvailable, MaskingPolicyVersion: row.MaskingPolicyVersion,
		MaskedTradeID: row.MaskedTradeID, MaskedOrderID: row.MaskedOrderID,
		Fields: make([]sourceFieldResponse, 0, len(row.Fields)), CapturedAt: row.CapturedAt,
	}
	if row.RawDeleted {
		response.RawAvailability = "DELETED"
	}
	for _, field := range row.Fields {
		response.Fields = append(response.Fields, sourceFieldResponse(field))
	}

	return response
}
