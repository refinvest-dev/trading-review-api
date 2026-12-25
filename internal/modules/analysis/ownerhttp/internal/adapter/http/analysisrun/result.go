package analysisrun

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

func (h *Handler) review(
	ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
) {
	review, err := readOne(ctx, r, request, h.options.Access.GetReview,
		func(ctx context.Context, owner int64) (resultquery.Review, error) {
			return h.options.GetReview(ctx, resultquery.ReviewQuery{OwnerID: owner, RunID: id})
		})
	var response reviewResponse
	if err == nil {
		response, err = toReview(review, id)
	}
	if err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}

	writeJSON(ctx, w, r, http.StatusOK, response)
}

func (h *Handler) metric(metricID string) operation {
	return func(
		ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
	) {
		metric, err := readOne(ctx, r, request, h.options.Access.GetMetric,
			func(ctx context.Context, owner int64) (resultquery.Metric, error) {
				return h.options.GetMetric(ctx, resultquery.MetricQuery{OwnerID: owner, RunID: id, MetricID: metricID})
			})
		var response metricResponse
		if err == nil {
			response, err = toMetric(metric, id, metricID)
		}
		if err != nil {
			writeError(w, r, traceID(ctx), err)
			return
		}

		writeJSON(ctx, w, r, http.StatusOK, response)
	}
}

// reviewResponse is TradingReview. Its lineage is null until a comparison of versions is adopted, and findings
// stay empty while the pinned rule set makes none.
type reviewResponse struct {
	RunID              string           `json:"analysisRunId"`
	RevisionID         string           `json:"ledgerRevisionId"`
	ResultHash         string           `json:"resultHash"`
	EvidenceHash       string           `json:"evidenceHash"`
	Period             json.RawMessage  `json:"analysisPeriod"`
	QualitySummary     json.RawMessage  `json:"qualitySummary"`
	CapabilitySnapshot []string         `json:"capabilitySnapshot"`
	Metrics            []metricResponse `json:"metrics"`
	Findings           []struct{}       `json:"findings"`
	VersionSet         json.RawMessage  `json:"analyticsVersionSet"`
	Config             json.RawMessage  `json:"analysisConfig"`
	ConfigHash         string           `json:"analysisConfigHash"`
	Lineage            *struct{}        `json:"lineage"`
	FundingTreatment   string           `json:"fundingTreatment"`
	OutcomeBasis       string           `json:"outcomeBasis"`
	CreatedAt          time.Time        `json:"createdAt"`
}

// metricResponse is BehaviorMetric. The values keep the form of their definition.
type metricResponse struct {
	ID                   string              `json:"id"`
	RunID                string              `json:"analysisRunId"`
	DefinitionID         string              `json:"definitionId"`
	DefinitionVersion    string              `json:"definitionVersion"`
	Status               string              `json:"status"`
	FindingEligibility   string              `json:"findingEligibility"`
	Period               json.RawMessage     `json:"analysisPeriod"`
	PopulationCount      int64               `json:"populationCount"`
	EligibleCount        int64               `json:"eligibleCount"`
	ExcludedCount        int64               `json:"excludedCount"`
	ExcludedReasonCounts map[string]int64    `json:"excludedReasonCounts"`
	RequiredCapabilities []string            `json:"requiredCapabilities"`
	CapabilitySnapshot   []string            `json:"capabilitySnapshot"`
	Values               json.RawMessage     `json:"values"`
	Memberships          membershipsResponse `json:"memberships"`
	FundingTreatment     string              `json:"fundingTreatment"`
	OutcomeBasis         string              `json:"outcomeBasis"`
	ResultHash           string              `json:"resultHash"`
}

type membershipsResponse struct {
	Items []membershipResponse `json:"items"`
	Total int64                `json:"total"`
}

type membershipResponse struct {
	ReviewUnitID    string  `json:"reviewUnitId"`
	Role            string  `json:"role"`
	ExclusionReason *string `json:"exclusionReason"`
}

// toReview refuses a state the public schema cannot carry.
func toReview(review resultquery.Review, id string) (reviewResponse, error) {
	if strconv.FormatInt(review.RunID, 10) != id || review.RevisionID == "" ||
		!domain.IsSHA256(review.ResultHash) || !domain.IsSHA256(review.EvidenceHash) ||
		!domain.IsSHA256(review.AnalysisConfigHash) || !json.Valid(review.VersionSet) ||
		!json.Valid(review.AnalysisConfig) || !json.Valid(review.QualitySummary) ||
		!json.Valid(review.Basis.Period) || review.CapabilitySnapshot == nil || review.PublishedAt.IsZero() {
		return reviewResponse{}, resultquery.ErrIntegrity
	}
	expected := domain.MetricIDs()
	if len(review.Metrics) != len(expected) {
		return reviewResponse{}, resultquery.ErrIntegrity
	}

	metrics := make([]metricResponse, 0, len(expected))
	for i, metricID := range expected {
		metric, err := toMetric(review.Metrics[i], id, metricID)
		if err != nil {
			return reviewResponse{}, err
		}
		metrics = append(metrics, metric)
	}

	return reviewResponse{
		RunID:              id,
		RevisionID:         review.RevisionID,
		ResultHash:         review.ResultHash,
		EvidenceHash:       review.EvidenceHash,
		Period:             review.Basis.Period,
		QualitySummary:     review.QualitySummary,
		CapabilitySnapshot: review.CapabilitySnapshot,
		Metrics:            metrics,
		Findings:           []struct{}{},
		VersionSet:         review.VersionSet,
		Config:             review.AnalysisConfig,
		ConfigHash:         review.AnalysisConfigHash,
		FundingTreatment:   review.Basis.FundingTreatment,
		OutcomeBasis:       review.Basis.OutcomeBasis,
		CreatedAt:          review.PublishedAt.UTC(),
	}, nil
}

func toMetric(metric resultquery.Metric, id, metricID string) (metricResponse, error) {
	shown := metric.Memberships
	if strconv.FormatInt(metric.RunID, 10) != id || metric.ID != metricID || !domain.IsSHA256(metric.ResultHash) ||
		metric.DefinitionVersion == "" || metric.Status == "" || metric.FindingEligibility == "" ||
		metric.PopulationCount < 0 || metric.EligibleCount < 0 || metric.ExcludedCount < 0 ||
		metric.ExcludedReasonCounts == nil || metric.RequiredCapabilities == nil || metric.CapabilitySnapshot == nil ||
		!json.Valid(metric.Values) || !json.Valid(metric.Basis.Period) ||
		int64(len(shown.Items)) != min(shown.Total, resultquery.MembershipPreview) {
		return metricResponse{}, resultquery.ErrIntegrity
	}

	items := make([]membershipResponse, 0, len(shown.Items))
	for _, item := range shown.Items {
		if item.ReviewUnitID == "" || item.Role == "" || item.ExclusionReason != nil && item.Role != "EXCLUDED" {
			return metricResponse{}, resultquery.ErrIntegrity
		}
		items = append(items, membershipResponse(item))
	}

	return metricResponse{
		ID:                   metric.ID,
		RunID:                id,
		DefinitionID:         metric.ID,
		DefinitionVersion:    metric.DefinitionVersion,
		Status:               metric.Status,
		FindingEligibility:   metric.FindingEligibility,
		Period:               metric.Basis.Period,
		PopulationCount:      metric.PopulationCount,
		EligibleCount:        metric.EligibleCount,
		ExcludedCount:        metric.ExcludedCount,
		ExcludedReasonCounts: metric.ExcludedReasonCounts,
		RequiredCapabilities: metric.RequiredCapabilities,
		CapabilitySnapshot:   metric.CapabilitySnapshot,
		Values:               metric.Values,
		Memberships:          membershipsResponse{Items: items, Total: shown.Total},
		FundingTreatment:     metric.Basis.FundingTreatment,
		OutcomeBasis:         metric.Basis.OutcomeBasis,
		ResultHash:           metric.ResultHash,
	}, nil
}
