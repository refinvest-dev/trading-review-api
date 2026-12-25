package analysisrun

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

// runResponse is TradingAnalysisRun. startedAt is optional and no stored value backs it yet.
type runResponse struct {
	ID            string           `json:"id"`
	BookID        string           `json:"tradingBookId"`
	RevisionID    string           `json:"ledgerRevisionId"`
	Status        string           `json:"status"`
	ProgressStage string           `json:"progressStage"`
	VersionSet    json.RawMessage  `json:"analyticsVersionSet"`
	Config        json.RawMessage  `json:"analysisConfig"`
	ConfigHash    string           `json:"analysisConfigHash"`
	QualityStatus string           `json:"qualityStatus"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	ResultID      string           `json:"resultId,omitempty"`
	ResultHash    string           `json:"resultHash,omitempty"`
	EvidenceHash  string           `json:"evidenceHash,omitempty"`
	CompletedAt   *time.Time       `json:"completedAt,omitempty"`
	Failure       *failureResponse `json:"failure,omitempty"`
}

type failureResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type pageResponse struct {
	Items []runResponse `json:"items"`
	Page  int64         `json:"page"`
	Size  int32         `json:"size"`
	Total int64         `json:"total"`
}

const failureMessage = "분석을 완료하지 못했습니다."

// toResponse refuses a state the public schema cannot carry.
func toResponse(run contract.Run) (runResponse, error) {
	if run.ID <= 0 || run.BookID <= 0 || run.RevisionID == "" || run.ProgressStage == "" ||
		!json.Valid(run.VersionSet) || !json.Valid(run.AnalysisConfig) || run.AnalysisConfigHash == "" ||
		run.QualityStatus == "" || run.CreatedAt.IsZero() || run.UpdatedAt.IsZero() ||
		(run.Result != nil) != (run.Status == domain.StatusCompleted) {
		return runResponse{}, contract.ErrIntegrity
	}

	out := runResponse{
		ID:            strconv.FormatInt(run.ID, 10),
		BookID:        strconv.FormatInt(run.BookID, 10),
		RevisionID:    run.RevisionID,
		Status:        run.Status,
		ProgressStage: run.ProgressStage,
		VersionSet:    run.VersionSet,
		Config:        run.AnalysisConfig,
		ConfigHash:    run.AnalysisConfigHash,
		QualityStatus: run.QualityStatus,
		CreatedAt:     run.CreatedAt.UTC(),
		UpdatedAt:     run.UpdatedAt.UTC(),
	}

	switch run.Status {
	case "PENDING", "RUNNING":
		if run.CompletedAt != nil || run.Failure != nil {
			return runResponse{}, contract.ErrIntegrity
		}
	case domain.StatusCompleted:
		if run.CompletedAt == nil || run.Failure != nil || run.Result.ID <= 0 ||
			!domain.IsSHA256(run.Result.ResultHash) || !domain.IsSHA256(run.Result.EvidenceHash) {
			return runResponse{}, contract.ErrIntegrity
		}
		completed := run.CompletedAt.UTC()
		out.CompletedAt = &completed
		out.ResultID = strconv.FormatInt(run.Result.ID, 10)
		out.ResultHash, out.EvidenceHash = run.Result.ResultHash, run.Result.EvidenceHash
	case "FAILED":
		if run.CompletedAt == nil || run.Failure == nil || !domain.IsPublicFailureCode(run.Failure.Code) {
			return runResponse{}, contract.ErrIntegrity
		}
		completed := run.CompletedAt.UTC()
		out.CompletedAt = &completed
		out.Failure = &failureResponse{
			Code: run.Failure.Code, Message: failureMessage, Retryable: run.Failure.Retryable,
		}
	default:
		return runResponse{}, contract.ErrIntegrity
	}

	return out, nil
}

func writeRun(ctx context.Context, w http.ResponseWriter, r *http.Request, status int, run contract.Run) {
	response, err := toResponse(run)
	if err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}

	writeJSON(ctx, w, r, status, response)
}

// writePage checks the whole page before the status is sent.
func writePage(ctx context.Context, w http.ResponseWriter, r *http.Request, input query.ListQuery, page query.Page) {
	expected := min(int64(input.Size), max(page.Total-input.Page*int64(input.Size), 0))
	if page.Page != input.Page || page.Size != input.Size || page.Total < 0 || page.Items == nil ||
		int64(len(page.Items)) != expected {
		writeError(w, r, traceID(ctx), query.ErrIntegrity)
		return
	}

	response := pageResponse{Items: make([]runResponse, 0, len(page.Items)), Page: page.Page, Size: page.Size, Total: page.Total}
	for i, run := range page.Items {
		item, err := toResponse(run)
		if err == nil && (item.BookID != input.BookID || i > 0 && !listedBefore(page.Items[i-1], run)) {
			err = query.ErrIntegrity
		}
		if err != nil {
			writeError(w, r, traceID(ctx), err)
			return
		}
		response.Items = append(response.Items, item)
	}

	writeJSON(ctx, w, r, http.StatusOK, response)
}

// listedBefore is createdAt descending, then Run ID ascending.
func listedBefore(first, second contract.Run) bool {
	return first.CreatedAt.After(second.CreatedAt) || first.CreatedAt.Equal(second.CreatedAt) && first.ID < second.ID
}

func writeJSON(ctx context.Context, w http.ResponseWriter, r *http.Request, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		writeError(w, r, traceID(ctx), contract.ErrIntegrity)
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func traceID(ctx context.Context) string { return tracecontext.ID(ctx) }
