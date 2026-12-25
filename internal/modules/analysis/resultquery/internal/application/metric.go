package application

import (
	"context"
	"encoding/json"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

// metricsOf reads the named Metrics in their order. A published result has all of them.
func metricsOf(
	ctx context.Context, reader port.Reader, run domain.Run, result domain.PublishedResult, capability, ids []string,
) ([]contract.Metric, error) {
	basis, err := basisOf(run.Config)
	if err != nil {
		return nil, err
	}
	stored, err := reader.MetricsByIDs(ctx, run.ID, ids)
	if err != nil {
		return nil, err
	}
	if len(stored) != len(ids) {
		return nil, contract.ErrIntegrity
	}

	metrics := make([]contract.Metric, 0, len(ids))
	for i, id := range ids {
		metric, err := parseMetric(stored[i], id)
		if err != nil {
			return nil, err
		}
		metric.RunID, metric.ResultHash = run.ID, result.ResultHash
		metric.Basis, metric.CapabilitySnapshot = basis, capability
		metrics = append(metrics, metric)
	}

	return metrics, nil
}

func basisOf(config []byte) (contract.Basis, error) {
	var stored struct {
		Period           json.RawMessage `json:"analysisPeriod"`
		FundingTreatment string          `json:"fundingTreatment"`
		OutcomeBasis     string          `json:"outcomeBasis"`
	}
	if json.Unmarshal(config, &stored) != nil || len(stored.Period) == 0 ||
		stored.FundingTreatment == "" || stored.OutcomeBasis == "" {
		return contract.Basis{}, contract.ErrIntegrity
	}

	return contract.Basis{
		Period: stored.Period, FundingTreatment: stored.FundingTreatment, OutcomeBasis: stored.OutcomeBasis,
	}, nil
}

// parseMetric reads a stored projection with exactly its public properties. The result was verified before it was
// published, so a projection of another form was not written by it.
func parseMetric(stored port.Metric, id string) (contract.Metric, error) {
	fields, err := strictjson.Object([]byte(stored.Projection), "id", "definitionId", "definitionVersion", "status",
		"findingEligibility", "requiredCapabilities", "populationCount", "eligibleCount", "excludedCount",
		"excludedReasonCounts", "values")
	if err != nil {
		return contract.Metric{}, contract.ErrIntegrity
	}

	metric := contract.Metric{Values: fields["values"], Memberships: stored.Memberships}
	var definitionID string
	for name, destination := range map[string]any{
		"id":                   &metric.ID,
		"definitionId":         &definitionID,
		"definitionVersion":    &metric.DefinitionVersion,
		"status":               &metric.Status,
		"findingEligibility":   &metric.FindingEligibility,
		"requiredCapabilities": &metric.RequiredCapabilities,
		"populationCount":      &metric.PopulationCount,
		"eligibleCount":        &metric.EligibleCount,
		"excludedCount":        &metric.ExcludedCount,
		"excludedReasonCounts": &metric.ExcludedReasonCounts,
	} {
		// A property that is not there does not decode either.
		if json.Unmarshal(fields[name], destination) != nil {
			return contract.Metric{}, contract.ErrIntegrity
		}
	}
	if stored.ID != id || metric.ID != id || definitionID != id || metric.DefinitionVersion == "" ||
		metric.Status == "" || metric.FindingEligibility == "" || metric.RequiredCapabilities == nil ||
		metric.ExcludedReasonCounts == nil || len(metric.Values) == 0 || metric.Values[0] != '{' {
		return contract.Metric{}, contract.ErrIntegrity
	}

	return metric, nil
}
