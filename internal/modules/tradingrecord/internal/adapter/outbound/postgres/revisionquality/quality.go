// Package revisionquality is the public quality summary of a published Revision, which the ImportSession
// queries and the Analysis Review both show.
package revisionquality

import (
	"encoding/json"

	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

// Summary is the SQL of the public TradingQualityReport of the Revision row aliased r. The capability is
// stored apart from the rest of the report.
const Summary = `r.quality_report_json || jsonb_build_object('capability',r.capability_json)`

// Valid reports whether raw is a TradingQualityReport with exactly its public properties.
func Valid(raw []byte) bool {
	fields, err := strictjson.Object(raw, "qualityStatus", "rowCountsByArtifactRole", "ignoredNonTradingRowCounts",
		"validationIssues", "reconciliationStatusCounts", "capability", "excludedReasonCounts")
	if err != nil || len(fields) != 7 {
		return false
	}
	var qualityStatus string
	if json.Unmarshal(fields["qualityStatus"], &qualityStatus) != nil {
		return false
	}
	switch qualityStatus {
	case "PENDING", "ACCEPTABLE", "ACCEPTABLE_WITH_EXCLUSIONS", "REJECTED":
	default:
		return false
	}
	for _, name := range []string{"rowCountsByArtifactRole", "ignoredNonTradingRowCounts", "reconciliationStatusCounts",
		"excludedReasonCounts"} {
		var counts map[string]*int64
		if json.Unmarshal(fields[name], &counts) != nil || counts == nil {
			return false
		}
		for _, count := range counts {
			if count == nil || *count < 0 {
				return false
			}
		}
	}
	var capabilities []string
	if json.Unmarshal(fields["capability"], &capabilities) != nil || capabilities == nil {
		return false
	}
	var issues []json.RawMessage
	if json.Unmarshal(fields["validationIssues"], &issues) != nil || issues == nil {
		return false
	}
	for _, issue := range issues {
		fields, err := strictjson.Object(issue, "code", "severity", "artifactRole", "sourceRowNumber", "field")
		if err != nil {
			return false
		}
		var value struct {
			Code, Severity, ArtifactRole string
			Field                        *string
			SourceRowNumber              *int64
		}
		if json.Unmarshal(issue, &value) != nil || value.Code == "" ||
			(value.Severity != "WARNING" && value.Severity != "ERROR") ||
			(value.ArtifactRole != "TRADE_HISTORY" && value.ArtifactRole != "POSITION_HISTORY") ||
			(value.SourceRowNumber != nil && *value.SourceRowNumber <= 0) || len(fields) < 3 {
			return false
		}
	}
	return true
}
